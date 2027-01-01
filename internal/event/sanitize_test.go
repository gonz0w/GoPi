package event

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSanitizeDataRedactsNestedKeysAndDiagnosticOutput(t *testing.T) {
	source := `api_key = os.Getenv("API_KEY")`
	modelText := `Explain Authorization: Bearer <token> without changing this example.`
	raw, err := json.Marshal(map[string]any{
		"nested": map[string]any{
			"apiKey": "nested-api-secret",
			"auth":   map[string]any{"refresh-token": "nested-refresh-secret"},
		},
		"stdout": "connected with Authorization: Bearer bearer-secret-value",
		"stderr": "PASSWORD=plain-password",
		"output": `provider response: {\"token\":\"escaped-secret\"}` + "\n" + source,
		"error":  "load key:\n-----BEGIN PRIVATE KEY-----\nprivate-material\n-----END PRIVATE KEY-----\nrequest failed",
		"source": source,
		"text":   modelText,
	})
	if err != nil {
		t.Fatal(err)
	}

	clean := SanitizeData(raw)
	for _, secret := range []string{"nested-api-secret", "nested-refresh-secret", "bearer-secret-value", "plain-password", "escaped-secret", "private-material"} {
		if strings.Contains(string(clean), secret) {
			t.Fatalf("sanitized data contains %q: %s", secret, clean)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(clean, &decoded); err != nil {
		t.Fatal(err)
	}
	nested := decoded["nested"].(map[string]any)
	if nested["apiKey"] != redactedValue || nested["auth"].(map[string]any)["refresh-token"] != redactedValue {
		t.Fatalf("nested sensitive fields were not redacted: %#v", nested)
	}
	if decoded["source"] != source || decoded["text"] != modelText {
		t.Fatalf("ordinary source/model text changed: source=%q text=%q", decoded["source"], decoded["text"])
	}
	if !strings.Contains(decoded["output"].(string), source) {
		t.Fatalf("source expression in tool output changed: %q", decoded["output"])
	}
	if !strings.Contains(decoded["error"].(string), "request failed") {
		t.Fatalf("useful diagnostic was removed: %q", decoded["error"])
	}
}

func TestSanitizeStripsControlsFromMetadataAndJSONKeys(t *testing.T) {
	ev := Event{Source: "tool/\x1b]0;title\x07safe", Data: json.RawMessage(`{"std\u001b[31mout":"ok"}`)}
	clean := Sanitize(ev)
	if clean.Source != "tool/safe" || strings.ContainsRune(string(clean.Data), '\x1b') || !strings.Contains(string(clean.Data), `"stdout"`) {
		t.Fatalf("metadata or JSON key was not sanitized: source=%q data=%s", clean.Source, clean.Data)
	}
}

func TestSanitizeDataRemovesANSIAndOSCTerminalControls(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"output": "\x1b[31mfailed\x1b[0m\n\x1b]0;stolen title\x07details",
		"text":   "model \x1b[2Janswer",
		"stderr": "before\x1b]8;;https://example.invalid\x1b\\link\x1b]8;;\x1b\\after",
	})
	if err != nil {
		t.Fatal(err)
	}
	clean := SanitizeData(raw)
	if strings.ContainsRune(string(clean), '\x1b') || strings.Contains(string(clean), "stolen title") || strings.Contains(string(clean), "example.invalid") {
		t.Fatalf("terminal controls survived: %q", clean)
	}
	if !strings.Contains(string(clean), "failed") || !strings.Contains(string(clean), "model answer") || !strings.Contains(string(clean), "linkafter") {
		t.Fatalf("visible text was not preserved: %q", clean)
	}
}

func TestSanitizeTextFailsClosedAtBound(t *testing.T) {
	secret := "Authorization: Bearer should-not-survive"
	value := strings.Repeat("x", maxSanitizedTextBytes+1) + secret
	clean := SanitizeText(value)
	if strings.Contains(clean, secret) || !strings.Contains(clean, "exceeded sanitization limit") {
		t.Fatalf("oversized text was not handled safely: len=%d suffix=%q", len(clean), clean[len(clean)-64:])
	}
}

func TestDiagnosticSanitizesBeforeLineSelection(t *testing.T) {
	raw := strings.Repeat("note\n", 14000) + "-----BEGIN PRIVATE KEY-----\nerror: private material\n-----END PRIVATE KEY-----\n\x1b[31mfailed password=hunter2"
	got := SanitizeDiagnostic(raw)
	if strings.Contains(got, "private material") || strings.Contains(got, "hunter2") || strings.Contains(got, "\x1b") || !strings.HasSuffix(got, "failed password=***") {
		t.Fatal("unsafe diagnostic text")
	}
	if SanitizeDiagnostic(strings.Repeat("x", maxSanitizedDataBytes+1)) != "" {
		t.Fatal("oversize diagnostic accepted")
	}
}
