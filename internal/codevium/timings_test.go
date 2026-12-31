package codevium

import (
	"bytes"
	"strings"
	"testing"
)

func TestTimingsCLI(t *testing.T) {
	for _, action := range []string{"submit", "propose"} {
		args := []string{action, "--timings", "--client", "/private/client", "--agent", "agent-a", "--work", "/private/work", "--port", "8000", "--model", "private-model", "--intent", "private intent"}
		if action == "submit" {
			args = append(args, "--targets", "private.go:Func")
		} else {
			args = append(args, "--state", "/private/state", "--function", "Func")
		}
		var out, diag bytes.Buffer
		err := run(t.Context(), args, &out, &diag)
		if err == nil || out.Len() != 0 || !strings.HasPrefix(diag.String(), "Worker timings (microseconds)\n") || strings.Contains(diag.String(), "private") {
			t.Errorf("%s missing safe timing display", action)
		}
		diag.Reset()
		if run(t.Context(), append(args, "--metrics"), &out, &diag) == nil || diag.Len() != 0 || out.Len() != 0 {
			t.Fatal("mixed output modes dispatched")
		}
	}
}
