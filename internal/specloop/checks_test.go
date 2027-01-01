package specloop

import (
	"context"
	"testing"

	"forge/internal/ferr"
	"forge/internal/planning"
)

func TestEmptyArgvIsNotPass(t *testing.T) {
	rt := &fakeRuntime{}
	report := RunChecks(context.Background(), rt, []planning.PlannedCheck{{Name: "empty"}})
	if report.AllPass {
		t.Fatal("empty argv AllPass")
	}
	if report.AllRan {
		t.Fatal("empty argv AllRan")
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestRunChecksMissingBinaryNotRun(t *testing.T) {
	rt := &fakeRuntime{}
	report := RunChecks(context.Background(), rt, []planning.PlannedCheck{
		{Name: "missing-bin", Command: []string{"forge-check-bin-not-on-path"}},
	})
	if report.AllPass {
		t.Fatal("missing binary AllPass")
	}
	if report.AllRan {
		t.Fatal("missing binary AllRan")
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestRunChecksNetworkDenyNotRun(t *testing.T) {
	rt := &fakeRuntime{networkErr: ferr.Policy("network", "denied")}
	report := RunChecks(context.Background(), rt, []planning.PlannedCheck{
		{Name: "net-gate", Command: []string{"echo", "ok"}, Hosts: []string{"example.invalid"}},
	})
	if report.AllPass {
		t.Fatal("network deny AllPass")
	}
	if report.AllRan {
		t.Fatal("network deny AllRan")
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestEmptyInputIsNotPass(t *testing.T) {
	rt := &fakeRuntime{}
	for _, checks := range [][]planning.PlannedCheck{nil, {}} {
		report := RunChecks(context.Background(), rt, checks)
		if report.AllPass {
			t.Fatal("empty input AllPass")
		}
		if report.AllRan {
			t.Fatal("empty input AllRan")
		}
		if len(report.Evidence) != 0 || len(report.FailingHashes) != 0 {
			t.Fatalf("empty input report=%+v", report)
		}
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestRunChecksCounts(t *testing.T) {
	checks := []planning.PlannedCheck{{Name: "ok", Command: []string{"go"}}, {Name: "bad", Command: []string{"go"}}, {Name: "empty"}}
	r := RunChecks(t.Context(), &fakeRuntime{exits: []int{0, 1}}, checks)
	c := r.Counts
	if c.Passed != 1 || c.Failed != 1 || c.Skipped != 1 || c.FirstFailure != 2 || c.Name != "bad" {
		t.Fatal(c)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r = RunChecks(ctx, &fakeRuntime{exits: []int{0, 0}}, checks)
	if !r.Counts.Cancelled || r.AllPass || r.AllRan || r.Counts.Passed != 0 {
		t.Fatal(r)
	}
}
