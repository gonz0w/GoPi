package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/codeintel"
	"forge/internal/config"
	"forge/internal/graph"
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/project"
	"forge/internal/session"
	"forge/internal/specloop"
	"forge/internal/tool"
)

type roleCheck struct{ tool.Runtime }

func (roleCheck) AllowCommand(string) error { return nil }
func (roleCheck) Workspace() string         { return "." }
func (roleCheck) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}

func TestRoleContextThroughSettlement(t *testing.T) {
	ctx := t.Context()
	mdl := &trackingModel{}
	rt, _ := testRuntime(t, mdl)
	root := rt.Cfg.Runtime.Workspace
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	rt.Policies = policy.New(map[string]config.Policy{"allowed": {Filesystem: config.FSRules{Read: []string{"workspace/main.go", "workspace/new.go"}}}}, root)
	const source = "package p\nfunc FixQuota()int{return first()}\nfunc first()int{return second()}\nfunc second()int{return third()}\nfunc third()int{return 998877}\nfunc unrelated()int{return 445566}\n"
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", source)
	write("private.go", "package p\nfunc FixQuota()int{return 444444}")
	rt.Intel = codeintel.Load(root)
	if err := rt.Intel.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "i.db")}); err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	pack := t.TempDir()
	if err := os.WriteFile(filepath.Join(pack, "checks.yaml"), []byte("checks:\n  - {id: lint, stage: produce, argv: [go, vet]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{pack}})
	if err != nil {
		t.Fatal(err)
	}
	rt.Checks = catalog
	svc, m := seedPlanningThroughRoadmap(t, rt)
	freeze := func(ctx context.Context, name string) string {
		t.Helper()
		ag := agent.Agent{Name: name, Policy: "allowed"}
		child := session.NewChild("p", name, "fake")
		rt.freezeRepositoryContext(ctx, child, ag, mdl, "unrelated")
		return child.Metadata[repositoryContextKey]
	}
	for _, name := range []string{"project-researcher", "milestone-researcher", "phase-planner", "roadmap-planner"} {
		got := freeze(ctx, name)
		if !strings.Contains(got, "validated") || strings.Contains(got, "main.go") || strings.Contains(got, "return") {
			t.Fatalf("%s %q", name, got)
		}
	}
	if _, err := svc.PlanNextPhase(ctx, planning.PhasePlan{MilestoneID: m, Tasks: []planning.PlannedTask{{Title: "FixQuota", AcceptanceCriteria: []string{"preserve limits"}, Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "version"}}}}}}); err != nil {
		t.Fatal(err)
	}
	actor := planning.Actor{RunID: "r", SessionID: "s", AgentID: "executor"}
	claim, err := svc.ClaimNextTask(ctx, actor)
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	claim, err = svc.BeginLoop(ctx, actor, claim.Attempt.ID)
	if err != nil {
		t.Fatal(err)
	}
	principal := authz.WithPrincipal(ctx, authz.Principal{RunID: "r", SessionID: "s", AgentID: "executor"})
	coordinator := specloop.Coordinator{Planning: svc, Catalog: rt.Checks, RunExecutor: func(ctx context.Context, name, prompt string) (string, error) {
		got := freeze(ctx, name)
		for _, want := range []string{"preserve limits", "main.go:2-2", "func FixQuota", "return third()"} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %s: %s", want, got)
			}
		}
		for _, bad := range []string{"445566", "998877", "private.go"} {
			if strings.Contains(got, bad) {
				t.Fatalf("unexpected %s: %s", bad, got)
			}
		}
		path := filepath.Join(root, "main.go")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		write("main.go", strings.Replace(source, "return first()", "return 42     ", 1))
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		write("new.go", "package p\nfunc Added()int{return 1212}\n")
		rt.maintainKnowledgeAfterTool(ctx, model.ToolCall{Name: "files.write", Arguments: json.RawMessage(`{"path":"new.go"}`)}, tool.Result{})
		return "changed", nil
	}}
	res, err := coordinator.Run(principal, *claim, roleCheck{})
	if err != nil || res.Status != "passed" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := freeze(ctx, "verifier"); got != "" {
		t.Fatalf("no report: %s", got)
	}
	for _, invalid := range []string{"null", "{}", `{"task_id":"other","all_pass":true,"all_ran":true,"skipped":false,"evidence":[]}`} {
		if got := freeze(graph.WithAgentOutput(ctx, graph.AgentOutputRequest{CheckReport: json.RawMessage(invalid)}), "verifier"); got != "" {
			t.Error("accepted invalid report", invalid)
		}
	}
	report := json.RawMessage(`{"task_id":"` + claim.Task.ID + `","all_pass":true,"all_ran":true,"skipped":false,"evidence":[{"content":"unit exit 0\nPRIVATE_OUTPUT"}]}`)
	got := freeze(graph.WithAgentOutput(ctx, graph.AgentOutputRequest{CheckReport: report}), "verifier")
	if !strings.Contains(got, "unit exit 0") || !strings.Contains(got, "return 1212") || !strings.Contains(got, "return 42") || strings.Contains(got, "PRIVATE_OUTPUT") || strings.Contains(got, "445566") || strings.Contains(got, "private.go") {
		t.Fatal(got)
	}
}
