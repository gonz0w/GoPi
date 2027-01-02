package specloop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"forge/internal/authz"
	"forge/internal/ferr"
	"forge/internal/planning"
	"forge/internal/tool"
)

type fakePlanner struct {
	settles      int
	blocks       int
	blockSummary string
}

func (f *fakePlanner) SettleAttempt(context.Context, planning.Actor, planning.AttemptSettlement) (planning.Attempt, error) {
	f.settles++
	return planning.Attempt{}, nil
}

func (f *fakePlanner) BlockAttempt(_ context.Context, _ planning.Actor, in planning.AttemptBlock) (planning.Attempt, error) {
	f.blocks++
	f.blockSummary = in.Summary
	return planning.Attempt{}, nil
}

type runtimeCall struct {
	command []string
}

type fakeRuntime struct {
	workspace  string
	exits      []int
	stderrs    []string
	commands   []string
	hosts      []string
	calls      []runtimeCall
	allowErr   error
	networkErr error
	run        func(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error)
}

func (r *fakeRuntime) Workspace() string { return r.workspace }

func (r *fakeRuntime) Run(ctx context.Context, command []string, opts tool.ExecOpts) (tool.ExecResult, error) {
	r.calls = append(r.calls, runtimeCall{command: append([]string(nil), command...)})
	if r.run != nil {
		return r.run(ctx, command, opts)
	}
	code := 1
	if len(r.exits) > 0 {
		code = r.exits[0]
		r.exits = r.exits[1:]
	}
	stderr := ""
	if len(r.stderrs) > 0 {
		stderr = r.stderrs[0]
		r.stderrs = r.stderrs[1:]
	}
	return tool.ExecResult{ExitCode: code, Stderr: stderr}, nil
}

func (r *fakeRuntime) AllowPath(string, string) error { return nil }

func (r *fakeRuntime) AllowCommand(cmd string) error {
	r.commands = append(r.commands, cmd)
	return r.allowErr
}

func (r *fakeRuntime) AllowNetwork(host string) error {
	r.hosts = append(r.hosts, host)
	return r.networkErr
}
func (r *fakeRuntime) Hook(context.Context, string, string) string { return "" }

func TestLoopPassesAfterRepair(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	var executorName string
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(_ context.Context, name, _ string) (string, error) {
			executorCalls++
			executorName = name
			return "implemented", nil
		},
	}
	rt := &fakeRuntime{exits: []int{1, 0}, stderrs: []string{"main.go:2:3: invalid"}}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			ID: "task-1",
			Checks: []planning.PlannedCheck{{
				Name:    "unit",
				Command: []string{"go", "test", "-run", "TestUnit"},
			}},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if executorCalls != 2 || executorName != "executor" {
		t.Fatalf("executor calls=%d name=%q", executorCalls, executorName)
	}
	if planner.settles != 1 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 0 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "passed" {
		t.Fatalf("status=%q", result.Status)
	}
	if result.RepairCount != 1 {
		t.Fatalf("RepairCount=%d", result.RepairCount)
	}
	if len(result.Evidence) == 0 || result.Evidence[len(result.Evidence)-1].Kind != "check" {
		t.Fatalf("evidence=%+v", result.Evidence)
	}
}

func TestLoopBlocksWhenChecksMissing(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			executorCalls++
			return "implemented", nil
		},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, planning.ClaimedTask{Attempt: planning.Attempt{ID: "attempt-1"}}, &fakeRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "blocked" {
		t.Fatalf("status=%q", result.Status)
	}
	if executorCalls != 0 {
		t.Fatalf("executor calls=%d", executorCalls)
	}
	if !strings.Contains(result.Summary, "named checks missing") {
		t.Fatalf("summary=%q", result.Summary)
	}
}

func TestLoopCatalogOnlyPasses(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	var executorName string
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: format-gate\n    argv: [echo, format]\n    stage: produce\n  - id: vet-gate\n    argv: [echo, vet]\n    stage: produce\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(_ context.Context, name, _ string) (string, error) {
			executorCalls++
			executorName = name
			return "implemented", nil
		},
		Catalog: cat,
	}
	rt := &fakeRuntime{exits: []int{0, 0}}
	claim := planning.ClaimedTask{
		Task:    planning.Task{ID: "task-1"},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 1 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 0 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "passed" {
		t.Fatalf("status=%q", result.Status)
	}
	if result.Summary != "named checks passed" {
		t.Fatalf("summary=%q", result.Summary)
	}
	if executorName != "executor" {
		t.Fatalf("executor name=%q", executorName)
	}
	if executorCalls < 1 {
		t.Fatalf("executor calls=%d", executorCalls)
	}
	if len(result.Evidence) == 0 || result.Evidence[len(result.Evidence)-1].Kind != "check" {
		t.Fatalf("evidence=%+v", result.Evidence)
	}
}

func TestLoopRunsUnionedChecks(t *testing.T) {
	planner := &fakePlanner{}
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: cat-row\n    argv: [echo, cat]\n    stage: produce\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			return "implemented", nil
		},
		Catalog: cat,
	}
	rt := &fakeRuntime{exits: []int{0, 0}}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			ID: "task-1",
			Checks: []planning.PlannedCheck{{
				Name:    "task-row",
				Command: []string{"echo", "task"},
			}},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	if _, err := coord.Run(ctx, claim, rt); err != nil {
		t.Fatal(err)
	}
	if len(rt.calls) != 2 {
		t.Fatalf("Run calls=%d want 2", len(rt.calls))
	}
	if !slices.Equal(rt.calls[0].command, []string{"echo", "cat"}) {
		t.Fatalf("calls[0]=%v want [echo cat]", rt.calls[0].command)
	}
	if !slices.Equal(rt.calls[1].command, []string{"echo", "task"}) {
		t.Fatalf("calls[1]=%v want [echo task]", rt.calls[1].command)
	}
}

func TestLoopExhaustsRepairBudget(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			executorCalls++
			return "implemented", nil
		},
	}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test", "-run", "TestUnit"}}},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, &fakeRuntime{stderrs: []string{"main.go:1: fail", "main.go:1: fail"}})
	if err != nil {
		t.Fatal(err)
	}
	if executorCalls != 2 {
		t.Fatalf("executor calls=%d", executorCalls)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if !strings.Contains(planner.blockSummary, "repair budget exhausted") {
		t.Fatalf("block summary=%q", planner.blockSummary)
	}
	if result.Status != "exhausted" {
		t.Fatalf("status=%q", result.Status)
	}
}

func TestMixedFailuresAllowOneRepair(t *testing.T) {
	catalog, err := Load(LoadOptions{PackDirs: []string{filepath.Join("..", "..", "packs", "prime-directive")}})
	if err != nil {
		t.Fatal(err)
	}
	planner := &fakePlanner{}
	coord := Coordinator{
		Planning: planner, Catalog: catalog,
		RunExecutor: func(context.Context, string, string) (string, error) { return "implemented", nil },
	}
	rt := &fakeRuntime{exits: []int{1, 1, 1, 0, 0, 0}, stderrs: []string{"main.go:1: format"}}
	claim := planning.ClaimedTask{
		Task:    planning.Task{Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test"}}}},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "passed" || result.RepairCount != 1 || planner.settles != 1 || len(rt.calls) != 6 {
		t.Fatalf("status=%s summary=%q repairs=%d calls=%d", result.Status, result.Summary, result.RepairCount, len(rt.calls))
	}
}

func TestLoopFailureBudgets(t *testing.T) {
	const qualityRow = "  - {id: unit, argv: [go, test], stage: produce, class: quality}\n"
	const testRow = "  - {id: lint, argv: [go, vet], stage: both, class: test}\n"
	const verifyRow = "  - {id: lint, argv: [go, vet], stage: verify, class: quality}\n"
	const first = "main.go:1: class: test"
	const second = "main.go:2: class: quality"
	const quality = "quality failure budget exhausted"
	const tests = "test failure budget exhausted"
	const both = "quality and test failure budgets exhausted"
	for _, tc := range []struct {
		name, catalog, summary string
		output                 []string
		task                   bool
	}{
		{"quality only", qualityRow, quality, []string{first, second}, false},
		{"test only", testRow, tests, []string{first, second}, false},
		{"verify ID on task", verifyRow, tests, []string{first, second}, true},
		{"repeat both", qualityRow + testRow, "repair budget exhausted", []string{first, second, first, second}, false},
		{"only quality changes", qualityRow + testRow, quality, []string{first, second, second, second}, false},
		{"only test changes", qualityRow + testRow, tests, []string{first, second, first, first}, false},
		{"quality first", qualityRow + testRow, both, []string{first, first, second, second}, false},
		{"test first", testRow + qualityRow, both, []string{first, first, second, second}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writePackChecks(t, dir, "checks:\n"+tc.catalog)
			catalog, err := Load(LoadOptions{PackDirs: []string{dir}})
			if err != nil {
				t.Fatal(err)
			}
			planner := &fakePlanner{}
			coord := Coordinator{
				Planning: planner, Catalog: catalog, MaxDistinctFailures: 2,
				RunExecutor: func(context.Context, string, string) (string, error) { return "class: quality", nil },
			}
			claim := planning.ClaimedTask{Attempt: planning.Attempt{ID: "attempt-1"}}
			if tc.task {
				claim.Task.Checks = []planning.PlannedCheck{{Name: "lint", Command: []string{"go", "vet"}}}
			}
			ctx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
			rt := &fakeRuntime{stderrs: tc.output}
			result, err := coord.Run(ctx, claim, rt)
			if err != nil {
				t.Fatal(err)
			}
			if result.Summary != tc.summary || planner.blockSummary != tc.summary || planner.blocks != 1 || planner.settles != 0 || result.RepairCount != 1 || len(rt.calls) != len(tc.output) {
				t.Fatalf("summary=%q planner=%+v repairs=%d calls=%d", result.Summary, planner, result.RepairCount, len(rt.calls))
			}
		})
	}
}

func TestLoopBlocksOnDistinctHashes(t *testing.T) {
	planner := &fakePlanner{}
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			return "implemented", nil
		},
		MaxDistinctFailures: 2,
	}
	rt := &fakeRuntime{stderrs: []string{
		"main.go:1: FAIL: TestAlpha assertion one",
		"main.go:1: FAIL: TestBeta assertion two",
		"main.go:1: FAIL: TestGamma assertion three",
	}}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test", "-run", "TestUnit"}}},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if planner.blockSummary != "test failure budget exhausted" {
		t.Fatalf("block summary=%q", planner.blockSummary)
	}
	if result.Status != "blocked" {
		t.Fatalf("status=%q", result.Status)
	}
}

func TestLoopSameHashDoesNotStrikeOut(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			executorCalls++
			return "implemented", nil
		},
	}
	rt := &fakeRuntime{stderrs: []string{
		"2026-08-31T16:00:00Z FAIL: TestUnit assertion failed 0.3s\nmain.go:3: failed",
		"2026-08-31T16:00:01Z FAIL: TestUnit assertion failed 1.2s\nmain.go:3: failed",
		"2026-08-31T16:00:02Z FAIL: TestUnit assertion failed 0.8s",
	}}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test", "-run", "TestUnit"}}},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if executorCalls != 2 {
		t.Fatalf("executor calls=%d", executorCalls)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if !strings.Contains(planner.blockSummary, "repair budget exhausted") {
		t.Fatalf("block summary=%q", planner.blockSummary)
	}
	if result.Status != "exhausted" {
		t.Fatalf("status=%q", result.Status)
	}
}

func TestLoopBlocksWhenCheckNotRun(t *testing.T) {
	planner := &fakePlanner{}
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			return "implemented", nil
		},
	}
	rt := &fakeRuntime{
		run: func(_ context.Context, command []string, _ tool.ExecOpts) (tool.ExecResult, error) {
			if len(command) >= 4 && command[3] == "TestFirst" {
				return tool.ExecResult{ExitCode: 0}, nil
			}
			t.Fatalf("Run invoked for unrun check: %v", command)
			return tool.ExecResult{}, nil
		},
	}
	claim := planning.ClaimedTask{
		Task: planning.Task{
			Checks: []planning.PlannedCheck{
				{Name: "first", Command: []string{"go", "test", "-run", "TestFirst"}},
				{Name: "second"},
			},
		},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "blocked" {
		t.Fatalf("status=%q", result.Status)
	}
	if !strings.Contains(planner.blockSummary, "not run") && !strings.Contains(planner.blockSummary, "missing") {
		t.Fatalf("block summary=%q", planner.blockSummary)
	}
	if len(rt.calls) != 1 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestLoopCatalogPolicyDeny(t *testing.T) {
	planner := &fakePlanner{}
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: echo-gate\n    argv: [echo, produce]\n    stage: produce\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			return "implemented", nil
		},
		Catalog: cat,
	}
	rt := &fakeRuntime{allowErr: ferr.Policy("command", "denied")}
	claim := planning.ClaimedTask{
		Task:    planning.Task{ID: "task-1"},
		Attempt: planning.Attempt{ID: "attempt-1"},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, claim, rt)
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "blocked" {
		t.Fatalf("status=%q", result.Status)
	}
	if !strings.Contains(planner.blockSummary, "not run") {
		t.Fatalf("block summary=%q", planner.blockSummary)
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
}

func TestLoopDoesNotTreatDiagnoseMissingAsPass(t *testing.T) {
	planner := &fakePlanner{}
	var executorCalls int
	coord := &Coordinator{
		Planning: planner,
		RunExecutor: func(context.Context, string, string) (string, error) {
			executorCalls++
			return "implemented", nil
		},
	}
	rt := &fakeRuntime{
		run: func(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
			return tool.ExecResult{ExitCode: 0, Stderr: "no diagnose command"}, nil
		},
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{
		AgentID: "executor", SessionID: "session-1", RunID: "run-1",
	})
	result, err := coord.Run(ctx, planning.ClaimedTask{Attempt: planning.Attempt{ID: "attempt-1"}}, rt)
	if err != nil {
		t.Fatal(err)
	}
	if planner.settles != 0 {
		t.Fatalf("SettleAttempt calls=%d", planner.settles)
	}
	if planner.blocks != 1 {
		t.Fatalf("BlockAttempt calls=%d", planner.blocks)
	}
	if result.Status != "blocked" {
		t.Fatalf("status=%q", result.Status)
	}
	if executorCalls != 0 {
		t.Fatalf("executor calls=%d", executorCalls)
	}
	if len(rt.calls) != 0 {
		t.Fatalf("Run calls=%d", len(rt.calls))
	}
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	dir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		src := string(body)
		if strings.Contains(src, "Diagnose") || strings.Contains(src, "DiagnoseWithRunner") {
			t.Fatalf("%s references Diagnose", name)
		}
		if strings.Contains(src, "forge/internal/codeintel") {
			t.Fatalf("%s imports codeintel", name)
		}
	}
}

func TestFailedExecutorCannotSettle(t *testing.T) {
	for _, mode := range []string{"error", "cancel", "repair", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "s", RunID: "r"}))
			defer cancel()
			p := &fakePlanner{}
			rt := &fakeRuntime{exits: []int{0}}
			if mode == "repair" {
				rt.exits = []int{1, 0}
				rt.stderrs = []string{"main.go:2: invalid"}
			}
			calls := 0
			c := Coordinator{Planning: p, RunExecutor: func(context.Context, string, string) (string, error) {
				calls++
				if mode == "cancel" {
					cancel()
					return "completed", nil
				}
				if mode == "conflict" || mode == "repair" && calls == 1 {
					return "completed", nil
				}
				return "", os.ErrPermission
			}}
			if mode == "conflict" {
				c.Catalog = &Catalog{rows: []catalogRow{{ID: "unit", Stage: "produce", Argv: []string{"go", "vet"}}}}
			}
			claim := planning.ClaimedTask{Task: planning.Task{Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test"}}}}, Attempt: planning.Attempt{ID: "attempt"}}
			got, err := c.Run(ctx, claim, rt)
			wantChecks := 0
			if mode == "repair" {
				wantChecks = 1
			}
			if p.settles != 0 || len(rt.calls) != wantChecks || mode == "conflict" && calls != 0 {
				t.Fatalf("status=%s settles=%d checks=%d executor=%d", got.Status, p.settles, len(rt.calls), calls)
			}
			if mode == "cancel" {
				if err != context.Canceled {
					t.Fatal(err)
				}
				return
			}
			if err != nil || got.Status != "blocked" || p.blocks != 1 || strings.Contains(got.Summary, os.ErrPermission.Error()) {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestNoBlindRepair(t *testing.T) {
	for _, output := range []string{"no location", "../private.go:2: fail", "/tmp/out.go:1: fail", "x.go:0: fail", "x.go:9999999999999: fail"} {
		p := &fakePlanner{}
		calls := 0
		c := Coordinator{Planning: p, RunExecutor: func(context.Context, string, string) (string, error) { calls++; return "", nil }}
		ctx := authz.WithPrincipal(t.Context(), authz.Principal{AgentID: "executor", SessionID: "s", RunID: "r"})
		got, err := c.Run(ctx, planning.ClaimedTask{Task: planning.Task{Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test"}}}}}, &fakeRuntime{exits: []int{1, 0}, stderrs: []string{output}})
		if err != nil || calls != 1 || got.Status != "blocked" || p.settles != 0 {
			t.Fatalf("%s: %d %+v %v", output, calls, got, err)
		}
	}
}
