package codevium

import (
	"bytes"
	"context"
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
		if !strings.HasSuffix(diag.String(), "Input tokens  unknown\nCached input tokens  unknown\nOutput tokens  unknown\nPeak memory (bytes)  unknown\n") {
			t.Errorf("%s missing usage display", action)
		}
		if err == nil || out.Len() != 0 || !strings.HasPrefix(diag.String(), "Worker timings (microseconds)\nContext  ") || !strings.Contains(diag.String(), "\nFirst token  unknown\nGeneration  unknown\nSandbox  unknown\nClient  ") || strings.Contains(diag.String(), "private") {
			t.Errorf("%s missing safe timing display", action)
		}
		diag.Reset()
		if run(t.Context(), append(args, "--metrics"), &out, &diag) == nil || diag.Len() != 0 || out.Len() != 0 {
			t.Fatal("mixed output modes dispatched")
		}
	}
}

func TestTimedWorkerDisplay(t *testing.T) {
	calls := 0
	result := proposal{Revision: "private revision"}
	got, display, err := timedWorker(t.Context(), func(ctx context.Context) (proposal, error) {
		calls++
		first, generation, sandbox := int64(0), int64(105), int64(902)
		a := currentAttempt(ctx)
		a.ContextUS, a.ClientUS = 14, 23
		a.FirstTokenUS, a.GenerationUS, a.SandboxUS = &first, &generation, &sandbox
		return result, nil
	})
	const want = "Worker timings (microseconds)\nContext  14\nFirst token  0\nGeneration  105\nSandbox  902\nClient  23"
	if calls != 1 || err != nil || got != result || !strings.HasPrefix(display, want+"\nQueue wait  unknown\nIndependent verification  unknown\n\nAttempt 1 (initial)\nInput tokens  unknown") {
		t.Fatal("unexpected timing display or changed submission")
	}
}
