package specloop

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"forge/internal/authz"
	"forge/internal/planning"
	"forge/internal/tool"
)

const coverageTask = "task-0123456789abcdef0123456789abcdef"
const coverageCatalog = `checks:
  - id: delta
    stage: produce
    argv: [go, cover-fixture]
    coverage:
      task_id: task-0123456789abcdef0123456789abcdef
      files: [a.go, pkg/b.go]
`

func TestCoverageDelta(t *testing.T) {
	const before = "a.go\t1\t3\npkg/b.go\t1\t2\nother.go\t0\t4\n"
	const gain = "pkg/b.go\t0\t2\na.go\t3\t3\n"
	for _, tc := range []struct {
		name, base, candidate string
		pass                  bool
	}{
		{"gain", before, gain, true},
		{"flat", before, before, false},
		{"outside only", before, strings.Replace(before, "0\t4", "4\t4", 1), false},
		{"loss", before, "a.go\t0\t3\npkg/b.go\t1\t2\n", false},
		{"new file", "a.go\t1\t3\n", gain, false},
		{"missing candidate", before, "a.go\t3\t3\n", false},
		{"missing baseline", "", gain, false},
		{"empty candidate", before, "", false},
		{"zero denominator", before, "a.go\t0\t0\npkg/b.go\t2\t2\n", false},
		{"oversize", before, gain + strings.Repeat("x", 1<<20) + "\t0\t1\n", false},
		{"overflow", before, gain + "big.go\t1\t4294967296\n", false},
		{"malformed", before, gain + "not a sample\n", false},
		{"changed totals", before, "a.go\t3\t4\npkg/b.go\t1\t1\n", false},
		{"duplicate", before, gain + "a.go\t3\t3\n", false},
		{"invalid counts", before, "a.go\t4\t3\npkg/b.go\t0\t2\n", false},
		{"invalid path", before, gain + "../a.go\t1\t1\n", false},
		{"truncated", before, gain, false},
		{"command failure", before, gain, false},
		{"denied", before, gain, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeForgeChecks(t, home, coverageCatalog)
			cat, err := Load(LoadOptions{Home: home})
			if err != nil {
				t.Fatal(err)
			}
			p := &fakePlanner{}
			var calls []string
			c := Coordinator{Planning: p, Catalog: cat, RunExecutor: func(context.Context, string, string) (string, error) {
				calls = append(calls, "edit")
				return "coverage passed", nil
			}}
			rt := &fakeRuntime{run: func(_ context.Context, cmd []string, _ tool.ExecOpts) (tool.ExecResult, error) {
				if !slices.Equal(cmd, []string{"go", "cover-fixture"}) {
					t.Fatal(cmd)
				}
				calls = append(calls, "measure")
				if len(calls) == 1 {
					return tool.ExecResult{Stdout: tc.base}, nil
				}
				if tc.name == "command failure" {
					return tool.ExecResult{Stdout: tc.candidate, ExitCode: 1, Stderr: "private diagnostic"}, nil
				}
				return tool.ExecResult{Stdout: tc.candidate, StdoutTruncated: tc.name == "truncated"}, nil
			}}
			if tc.name == "denied" {
				rt.allowErr = errors.New("private diagnostic")
			}
			claim := planning.ClaimedTask{Task: planning.Task{ID: coverageTask}, Attempt: planning.Attempt{ID: "attempt-1", TaskID: coverageTask}}
			ctx := authz.WithPrincipal(t.Context(), authz.Principal{AgentID: "executor", SessionID: "s", RunID: "r"})
			got, err := c.Run(ctx, claim, rt)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pass {
				if got.Status != "passed" || p.settles != 1 || !slices.Equal(calls, []string{"measure", "edit", "measure"}) || len(got.Evidence) != 1 || got.Evidence[0].Pass == nil {
					t.Fatalf("got %+v calls %v", got, calls)
				}
			} else if got.Status != "blocked" || p.blocks != 1 || p.settles != 0 {
				t.Fatalf("got %+v", got)
			}
			if tc.name == "denied" && len(calls) != 0 {
				t.Fatal(calls)
			}
			if (tc.name == "new file" || tc.name == "missing baseline") && len(calls) != 1 {
				t.Fatal(calls)
			}
			for _, ev := range got.Evidence {
				if strings.Contains(ev.Content, "private diagnostic") || strings.Contains(ev.Content, "a.go") {
					t.Fatal("raw output in evidence")
				}
			}
		})
	}
}

func TestCoverageStagesAndTrust(t *testing.T) {
	workspace := t.TempDir()
	writeForgeChecks(t, workspace, coverageCatalog)
	for _, tc := range []struct {
		name           string
		trusted, match bool
		want           []string
	}{
		{"ignored", false, true, []string{"edit", "test", "edit", "test"}},
		{"another task", true, false, []string{"edit", "test", "edit", "test"}},
		{"one baseline across repair", true, true, []string{"cover-fixture", "edit", "test", "edit", "test", "cover-fixture"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := Load(LoadOptions{Workspace: workspace, TrustProjectCommands: tc.trusted})
			if err != nil {
				t.Fatal(err)
			}
			var calls []string
			p := &fakePlanner{}
			coord := Coordinator{Planning: p, Catalog: cat, RunExecutor: func(context.Context, string, string) (string, error) {
				calls = append(calls, "edit")
				return "", nil
			}}
			failed := false
			rt := &fakeRuntime{run: func(_ context.Context, cmd []string, _ tool.ExecOpts) (tool.ExecResult, error) {
				calls = append(calls, cmd[1])
				if cmd[1] == "test" {
					if !failed {
						failed = true
						return tool.ExecResult{ExitCode: 1, Stderr: "main.go:1: failure"}, nil
					}
					return tool.ExecResult{}, nil
				}
				if failed {
					return tool.ExecResult{Stdout: "a.go\t1\t1\npkg/b.go\t0\t1\n"}, nil
				}
				return tool.ExecResult{Stdout: "a.go\t0\t1\npkg/b.go\t0\t1\n"}, nil
			}}
			taskID := coverageTask
			if !tc.match {
				taskID = "another-task"
			}
			claim := planning.ClaimedTask{Task: planning.Task{ID: taskID, Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test"}}}}, Attempt: planning.Attempt{ID: "attempt-1", TaskID: taskID}}
			ctx := authz.WithPrincipal(t.Context(), authz.Principal{AgentID: "executor", SessionID: "s", RunID: "r"})
			got, err := coord.Run(ctx, claim, rt)
			if err != nil || got.Status != "passed" || !slices.Equal(calls, tc.want) || len(rt.commands) != len(rt.calls) {
				t.Fatalf("got %+v calls %v err %v", got, calls, err)
			}
		})
	}
}

func TestCoverageIDWhitespace(t *testing.T) {
	for _, id := range []string{" delta", "delta ", "  ", "\tdelta", "delta\n", "\u00a0delta", "delta\u0085"} {
		home := t.TempDir()
		writeForgeChecks(t, home, strings.Replace(coverageCatalog, "id: delta", "id: "+strconv.Quote(id), 1))
		if _, err := Load(LoadOptions{Home: home}); err == nil {
			t.Errorf("accepted coverage ID %q", id)
		}
	}

	home := t.TempDir()
	body := strings.Replace(coverageCatalog, "id: delta", "id: statement delta", 1)
	writeForgeChecks(t, home, body+"  - {id: ' ordinary ', argv: [go, test], stage: produce}\n")
	cat, err := Load(LoadOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	checks := cat.ForStage("produce")
	if len(checks) != 2 || checks[0].Name != "statement delta" || checks[1].Name != " ordinary " {
		t.Fatalf("unexpected IDs: %+v", checks)
	}
}

func TestCoverageCatalogValidation(t *testing.T) {
	// Go treats U+0085 as whitespace but preserves U+FEFF inside a quoted path.
	home := t.TempDir()
	writeForgeChecks(t, home, strings.Replace(coverageCatalog, "a.go", "\"\\uFEFFa.go\"", 1))
	if _, err := Load(LoadOptions{Home: home}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to string }{
		{"a.go", "\"\\u0085a.go\""}, {"a.go", "\"a.go\\u0085\""},
		{"produce", "verify"}, {"produce", "both"}, {"produce", "produce\n    class: test"},
		{coverageTask, "wrong"}, {"files:", "paths:"}, {"files:", "unknown: true\n      files:"},
		{"[a.go, pkg/b.go]", "[]"}, {"a.go, pkg/b.go", "a.go, a.go"}, {"a.go, pkg/b.go", "../a.go"},
		{"a.go, pkg/b.go", "/a.go"}, {"a.go, pkg/b.go", "a/./b.go"}, {"a.go, pkg/b.go", "false"},
		{strings.Split(coverageCatalog, "coverage:")[1], " null\n"},
	} {
		home := t.TempDir()
		writeForgeChecks(t, home, strings.Replace(coverageCatalog, tc.from, tc.to, 1))
		if _, err := Load(LoadOptions{Home: home}); err == nil {
			t.Errorf("accepted %q", tc.to)
		}
	}
}

func TestCoverageCandidateAuthorization(t *testing.T) {
	home := t.TempDir()
	writeForgeChecks(t, home, strings.Replace(coverageCatalog, "stage: produce", "stage: produce\n    hosts: [collector.invalid]", 1))
	cat, err := Load(LoadOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"command", "host", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			p := &fakePlanner{}
			ctx, cancel := context.WithCancel(authz.WithPrincipal(t.Context(), authz.Principal{AgentID: "executor", SessionID: "s", RunID: "r"}))
			defer cancel()
			rt := &fakeRuntime{}
			rt.run = func(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
				if len(rt.calls) == 1 {
					return tool.ExecResult{Stdout: "a.go\t0\t1\npkg/b.go\t0\t1\n"}, nil
				}
				cancel()
				return tool.ExecResult{Stdout: "a.go\t1\t1\npkg/b.go\t1\t1\n"}, nil
			}
			coord := Coordinator{Planning: p, Catalog: cat, RunExecutor: func(context.Context, string, string) (string, error) {
				switch mode {
				case "command":
					rt.allowErr = errors.New("denied")
				case "host":
					rt.networkErr = errors.New("denied")
				}
				return "", nil
			}}
			claim := planning.ClaimedTask{Task: planning.Task{ID: coverageTask}, Attempt: planning.Attempt{ID: "attempt-1", TaskID: coverageTask}}
			got, err := coord.Run(ctx, claim, rt)
			if p.settles != 0 || len(rt.commands) != 2 {
				t.Fatal(got, rt.commands)
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) || p.blocks != 0 {
					t.Fatal(err, p)
				}
			} else if err != nil || p.blocks != 1 || len(rt.calls) != 1 {
				t.Fatal(got, err, rt.calls)
			}
		})
	}
}
