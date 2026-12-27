package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"forge/internal/tool"
)

func TestBoundObservationPreservesOrCompactsValidJSON(t *testing.T) {
	small := `{"status":"ok"}`
	if got := boundObservation(small, 2000); got != small {
		t.Fatalf("small JSON changed: %q", got)
	}
	padded := strings.Repeat(" ", 2100) + small
	got := boundObservation(padded, 2000)
	if got != small || !json.Valid([]byte(got)) {
		t.Fatalf("compacted JSON=%q", got)
	}
}

func TestBoundObservationTruncatesJSONAsValidEnvelope(t *testing.T) {
	raw, err := json.Marshal(map[string]any{"items": []string{strings.Repeat("alpha", 700), strings.Repeat("omega", 700)}})
	if err != nil {
		t.Fatal(err)
	}
	got := boundObservation(string(raw), 2000)
	if !json.Valid([]byte(got)) || utf8.RuneCountInString(got) > 2000 {
		t.Fatalf("invalid bounded JSON (%d runes): %q", utf8.RuneCountInString(got), got)
	}
	var envelope struct {
		Truncated    bool   `json:"truncated"`
		OmittedRunes int    `json:"omitted_runes"`
		Head         string `json:"head"`
		Tail         string `json:"tail"`
	}
	if err := json.Unmarshal([]byte(got), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Truncated || envelope.OmittedRunes <= 0 || !strings.Contains(envelope.Head, "alpha") || !strings.Contains(envelope.Tail, "omega") {
		t.Fatalf("truncation envelope=%+v", envelope)
	}
}

func TestFormatToolObservationBoundsTextAndIncludesErrors(t *testing.T) {
	content := "begin-" + strings.Repeat("界", 3000) + "-end"
	got := formatToolObservation(tool.Result{Content: content}, errors.New("permission denied"), 2000)
	if utf8.RuneCountInString(got) != 2000 {
		t.Fatalf("observation runes=%d", utf8.RuneCountInString(got))
	}
	for _, want := range []string{"Error: permission denied", "runes omitted", "-end"} {
		if !strings.Contains(got, want) {
			t.Fatalf("observation missing %q: %q", want, got)
		}
	}
}

func TestFormatToolObservationUsesStructuredData(t *testing.T) {
	got := formatToolObservation(tool.Result{Data: json.RawMessage(`{"value":1}`)}, nil, 2000)
	if got != `{"value":1}` {
		t.Fatalf("observation=%q", got)
	}
}

func TestFormatToolObservationPreservesContinuationMetadata(t *testing.T) {
	result := tool.Result{
		Content:      strings.Repeat("line\n", 1000),
		Truncated:    true,
		Continuation: json.RawMessage(`{"path":"large.txt","offset":100,"limit":100}`),
	}
	got := formatToolObservation(result, nil, 500)
	if !json.Valid([]byte(got)) || utf8.RuneCountInString(got) > 500 {
		t.Fatalf("invalid observation (%d runes): %q", utf8.RuneCountInString(got), got)
	}
	var envelope struct {
		Truncated    bool           `json:"truncated"`
		Continuation map[string]any `json:"continuation"`
	}
	if err := json.Unmarshal([]byte(got), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Truncated || envelope.Continuation["path"] != "large.txt" || envelope.Continuation["offset"] != float64(100) {
		t.Fatalf("observation envelope=%+v", envelope)
	}
}
