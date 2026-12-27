package cli

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"forge/internal/event"
)

func TestPrintEventsSanitizesToolOutputAndTerminalControls(t *testing.T) {
	basic := base64.StdEncoding.EncodeToString([]byte("user:password"))
	ch := make(chan event.Event, 3)
	ch <- event.New(event.ModelTextDelta, "model/test", "run", "session", map[string]any{
		"text": `Use token := os.Getenv("TOKEN"); provider said Bearer model-secret-value`,
	})
	ch <- event.New(event.ToolOutput, "tool/test", "run", "session", map[string]any{
		"output": "diagnostic\nAuthorization: Basic " + basic + "\nTOKEN=terminal-secret\n\x1b]0;unsafe\x07\x1b[31mfailed\x1b[0m",
	})
	ch <- event.New(event.ErrorEvent, "provider/test", "run", "session", map[string]any{
		"error": "provider: API_KEY=provider-secret",
	})
	close(ch)

	var output bytes.Buffer
	PrintEvents(&output, ch)
	got := output.String()
	for _, unsafe := range []string{"model-secret-value", basic, "terminal-secret", "provider-secret", "\x1b", "unsafe"} {
		if strings.Contains(got, unsafe) {
			t.Fatalf("printed output contains %q: %q", unsafe, got)
		}
	}
	if !strings.Contains(got, `token := os.Getenv("TOKEN")`) || !strings.Contains(got, "diagnostic") || !strings.Contains(got, "failed") || !strings.Contains(got, "provider:") {
		t.Fatalf("useful output was removed: %q", got)
	}
}
