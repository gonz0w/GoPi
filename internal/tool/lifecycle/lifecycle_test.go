package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/authz"
	"forge/internal/ferr"
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/specloop"
	"forge/internal/tool"
)

type fakeRuntime struct{ workspace string }

func (r fakeRuntime) Workspace() string { return r.workspace }
func (fakeRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}
func (fakeRuntime) AllowPath(string, string) error              { return nil }
func (fakeRuntime) AllowCommand(string) error                   { return nil }
func (fakeRuntime) AllowNetwork(string) error                   { return nil }
func (fakeRuntime) Hook(context.Context, string, string) string { return "" }

func TestPrimeDirectiveToolsLifecycle(t *testing.T) {
	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	registry := tool.NewRegistry()
	Register(registry, func(context.Context) (planning.API, error) { return service, nil }, nil)
	runtime := fakeRuntime{workspace: t.TempDir()}
	agentCtx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
	verifierCtx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "verifier", SessionID: "session-1", RunID: "run-2"})

	execute := func(ctx context.Context, name string, input any, target any) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Execute(ctx, name, raw, runtime)
		if err != nil || result.IsError {
			t.Fatalf("%s result=%+v err=%v", name, result, err)
		}
		if target != nil {
			if err := json.Unmarshal(result.Data, target); err != nil {
				t.Fatalf("decode %s: %v", name, err)
			}
		}
	}
	executeError := func(ctx context.Context, name string, input any, want string) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Execute(ctx, name, raw, runtime)
		if err == nil || !result.IsError || !strings.Contains(result.Content, want) {
			t.Fatalf("%s result=%+v err=%v, want %q", name, result, err, want)
		}
	}
	readWork := func() map[string]any {
		t.Helper()
		var work map[string]any
		execute(agentCtx, "lifecycle.status", map[string]any{"projection": "work"}, &work)
		return work
	}

	execute(agentCtx, "lifecycle.project", map[string]any{"action": "start", "name": "Example"}, nil)
	var question planning.Question
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "add_question", "prompt": "Who uses it?"}, &question)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "answer_question", "question_id": question.ID, "answer": "Operators"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "save_brief", "body": "Build the lifecycle"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "approve"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "project", "scope": "workspace", "summary": "Go and SQLite", "complete": true}, nil)
	var batch planning.BacklogBatch
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "draft", "items": []map[string]any{{"title": "Build feature"}}}, &batch)
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "approve", "batch_id": batch.ID}, nil)

	proposal := planning.MilestoneProposal{Title: "Release", DoneWhen: "verified", BacklogItemIDs: []string{batch.Items[0].ID}}
	var storedProposal planning.MilestoneProposal
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "propose", "proposal": proposal}, &storedProposal)
	var milestone planning.Milestone
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "confirm", "proposal_id": storedProposal.ID}, &milestone)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "start", "summary": "Research started"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "complete", "summary": "Research complete", "complete": true}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"milestone_id": milestone.ID, "phases": []map[string]any{{"title": "Core"}}}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"action": "approve", "milestone_id": milestone.ID}, nil)
	var phase planning.Phase
	execute(agentCtx, "lifecycle.phase", map[string]any{"milestone_id": milestone.ID, "tasks": []map[string]any{{"title": "Implement", "acceptance_criteria": []string{"works"}}}}, &phase)
	if work := readWork(); len(work) != 1 || work["next_action"] == nil {
		t.Fatalf("claim context should contain only the directive: %#v", work)
	}
	var claimed planning.ClaimedTask
	execute(agentCtx, "lifecycle.task", map[string]any{"action": "claim"}, &claimed)
	evidence := []map[string]any{{"kind": "test", "content": "passed"}}
	execute(agentCtx, "lifecycle.task", map[string]any{"action": "settle", "attempt_id": claimed.Attempt.ID, "summary": "implemented", "evidence": evidence}, nil)
	if raw, _ := json.Marshal(readWork()); strings.Contains(string(raw), "questions") || strings.Contains(string(raw), "backlog") || !strings.Contains(string(raw), claimed.Task.ID) {
		t.Fatalf("task verification context is not scoped: %s", raw)
	}
	execute(verifierCtx, "lifecycle.verify", map[string]any{"action": "task", "task_id": claimed.Task.ID, "verdict": "pass", "evidence": evidence}, nil)
	if raw, _ := json.Marshal(readWork()); strings.Contains(string(raw), "acceptance_criteria") || !strings.Contains(string(raw), "handoff") || !strings.Contains(string(raw), "passed") {
		t.Fatalf("milestone context should use compact handoffs: %s", raw)
	}
	execute(verifierCtx, "lifecycle.verify", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "verdict": "pass", "evidence": evidence}, nil)
	executeError(agentCtx, "lifecycle.uat", map[string]any{"milestone_id": milestone.ID, "outcome": "accepted", "notes": "confirmed"}, "recorded by a human")

	var status struct {
		NextAction planning.NextAction `json:"next_action"`
	}
	execute(agentCtx, "lifecycle.status", map[string]any{}, &status)
	if status.NextAction.Kind != planning.ActionProjectComplete {
		t.Fatalf("next action=%+v", status.NextAction)
	}
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "complete"}, nil)
	project, err := service.GetProject(context.Background())
	if err != nil || project.Status != planning.ProjectComplete {
		t.Fatalf("project=%+v err=%v", project, err)
	}
	if tasks, err := service.ListTasks(context.Background(), phase.ID); err != nil || len(tasks) != 1 || tasks[0].Status != planning.TaskVerified {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	projections := map[string][]string{
		"directive": {"next_action"},
		"work":      {"next_action"},
		"full":      {"status", "next_action", "questions", "brief", "project_research", "backlog", "plans"},
	}
	for projection, keys := range projections {
		raw, _ := json.Marshal(map[string]any{"projection": projection})
		result, err := registry.Execute(agentCtx, "lifecycle.status", raw, runtime)
		if err != nil || result.IsError {
			t.Fatalf("projection %s result=%+v err=%v", projection, result, err)
		}
		var payload map[string]any
		if err := json.Unmarshal(result.Data, &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload) != len(keys) {
			t.Fatalf("projection %s keys=%v", projection, payload)
		}
		for _, key := range keys {
			if _, ok := payload[key]; !ok {
				t.Fatalf("projection %s missing %s: %v", projection, key, payload)
			}
		}
	}
	bad, _ := registry.Execute(agentCtx, "lifecycle.status", json.RawMessage(`{"projection":"everything"}`), runtime)
	if !bad.IsError {
		t.Fatalf("invalid projection result=%+v", bad)
	}
}

func TestWorkProjectionRecordsAreBoundedAndIsolated(t *testing.T) {
	criteria := make([]planning.AcceptanceCriterion, 100)
	evidence := make([]planning.Evidence, 100)
	for i := range criteria {
		criteria[i] = planning.AcceptanceCriterion{ID: fmt.Sprintf("criterion-%d", i), Description: strings.Repeat("criterion ", 200)}
		evidence[i] = planning.Evidence{Kind: "test", Content: strings.Repeat("evidence ", 200), URI: strings.Repeat("u", 800)}
	}
	tasks := make([]planning.Task, 100)
	for i := range tasks {
		tasks[i] = planning.Task{
			ID: fmt.Sprintf("task-%d", i), Title: strings.Repeat("achievement ", 80), Description: strings.Repeat("implementation ", 300),
			Status: planning.TaskVerified, AcceptanceCriteria: criteria, Evidence: evidence,
		}
	}
	handoff := phaseHandoff(tasks)
	handoffRaw, err := json.Marshal(handoff)
	if err != nil {
		t.Fatal(err)
	}
	if tokens := model.EstimateTokens([]model.Message{{Role: "user", Content: string(handoffRaw)}}); tokens > 4000 {
		t.Fatalf("phase handoff tokens=%d, want <= 4000", tokens)
	}
	for _, prohibited := range []string{"description", "acceptance_criteria", "created_at", "updated_at"} {
		if strings.Contains(string(handoffRaw), prohibited) {
			t.Fatalf("phase handoff leaked %q: %s", prohibited, handoffRaw)
		}
	}
	if achievements := handoff["achievements"].([]map[string]any); len(achievements) != maxTaskAchievements {
		t.Fatalf("achievements=%d", len(achievements))
	}
	if got := handoff["evidence"].([]map[string]any); len(got) != maxHandoffEvidence {
		t.Fatalf("evidence=%d", len(got))
	}

	taskRaw, err := json.Marshal(compactTask(tasks[0], true))
	if err != nil {
		t.Fatal(err)
	}
	if tokens := model.EstimateTokens([]model.Message{{Role: "user", Content: string(taskRaw)}}); tokens > 8000 {
		t.Fatalf("task verification tokens=%d, want <= 8000", tokens)
	}
	for _, prohibited := range []string{"created_at", "updated_at", "phase_id"} {
		if strings.Contains(string(taskRaw), prohibited) {
			t.Fatalf("task verification leaked %q", prohibited)
		}
	}

	backlog := make([]planning.BacklogItem, 100)
	for i := range backlog {
		backlog[i] = planning.BacklogItem{ID: fmt.Sprintf("backlog-%d", i), Title: strings.Repeat("title ", 100), Notes: strings.Repeat("notes ", 300)}
	}
	if got := compactBacklog(backlog, true); len(got) != maxBacklogContextItems {
		t.Fatalf("backlog context items=%d", len(got))
	}
}

func TestPrimeDirectiveToolsRequirePrincipal(t *testing.T) {
	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	registry := tool.NewRegistry()
	Register(registry, func(context.Context) (planning.API, error) { return service, nil }, nil)
	result, err := registry.Execute(context.Background(), "lifecycle.status", nil, fakeRuntime{})
	if err == nil || !result.IsError {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestLoopToolBlocksWhenChecksMissing(t *testing.T) {
	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	registry := tool.NewRegistry()
	provider := func(context.Context) (planning.API, error) { return service, nil }
	Register(registry, provider, nil)
	RegisterLoop(registry, provider, specloop.Coordinator{
		RunExecutor: func(context.Context, string, string) (string, error) {
			return "", nil
		},
	})
	loop, err := registry.Lookup("lifecycle.loop")
	if err != nil {
		t.Fatal(err)
	}
	required, _ := loop.Schema()["required"].([]string)
	found := false
	for _, field := range required {
		if field == "attempt_id" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("schema required=%v, want attempt_id", required)
	}

	runtime := fakeRuntime{workspace: t.TempDir()}
	agentCtx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
	execute := func(ctx context.Context, name string, input any, target any) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Execute(ctx, name, raw, runtime)
		if err != nil || result.IsError {
			t.Fatalf("%s result=%+v err=%v", name, result, err)
		}
		if target != nil {
			if err := json.Unmarshal(result.Data, target); err != nil {
				t.Fatalf("decode %s: %v", name, err)
			}
		}
	}

	execute(agentCtx, "lifecycle.project", map[string]any{"action": "start", "name": "Example"}, nil)
	var question planning.Question
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "add_question", "prompt": "Who uses it?"}, &question)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "answer_question", "question_id": question.ID, "answer": "Operators"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "save_brief", "body": "Build the lifecycle"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "approve"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "project", "scope": "workspace", "summary": "Go and SQLite", "complete": true}, nil)
	var batch planning.BacklogBatch
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "draft", "items": []map[string]any{{"title": "Build feature"}}}, &batch)
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "approve", "batch_id": batch.ID}, nil)
	proposal := planning.MilestoneProposal{Title: "Release", DoneWhen: "verified", BacklogItemIDs: []string{batch.Items[0].ID}}
	var storedProposal planning.MilestoneProposal
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "propose", "proposal": proposal}, &storedProposal)
	var milestone planning.Milestone
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "confirm", "proposal_id": storedProposal.ID}, &milestone)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "start", "summary": "Research started"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "complete", "summary": "Research complete", "complete": true}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"milestone_id": milestone.ID, "phases": []map[string]any{{"title": "Core"}}}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"action": "approve", "milestone_id": milestone.ID}, nil)
	var phase planning.Phase
	execute(agentCtx, "lifecycle.phase", map[string]any{"milestone_id": milestone.ID, "tasks": []map[string]any{{"title": "Implement", "acceptance_criteria": []string{"works"}}}}, &phase)
	var claimed planning.ClaimedTask
	execute(agentCtx, "lifecycle.task", map[string]any{"action": "claim"}, &claimed)

	raw, err := json.Marshal(map[string]any{"attempt_id": claimed.Attempt.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := registry.Execute(agentCtx, "lifecycle.loop", raw, runtime)
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.loop result=%+v err=%v", result, err)
	}
	tasks, err := service.ListTasks(context.Background(), phase.ID)
	if err != nil || len(tasks) != 1 || tasks[0].Status != planning.TaskBlocked {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
}

type countingRuntime struct {
	workspace string
	calls     []struct{ command []string }
}

func (r *countingRuntime) Workspace() string { return r.workspace }

func (r *countingRuntime) Run(_ context.Context, command []string, _ tool.ExecOpts) (tool.ExecResult, error) {
	r.calls = append(r.calls, struct{ command []string }{command: append([]string(nil), command...)})
	return tool.ExecResult{}, nil
}

func (*countingRuntime) AllowPath(string, string) error              { return nil }
func (*countingRuntime) AllowCommand(string) error                   { return nil }
func (*countingRuntime) AllowNetwork(string) error                   { return nil }
func (*countingRuntime) Hook(context.Context, string, string) string { return "" }

func TestChecksTaskUnionCallsRunChecks(t *testing.T) {
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte("checks:\n  - id: gofmt\n    argv: [echo, fmt]\n    stage: both\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}

	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	registry := tool.NewRegistry()
	Register(registry, func(context.Context) (planning.API, error) { return service, nil }, cat)
	runtime := &countingRuntime{workspace: t.TempDir()}
	agentCtx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
	verifierCtx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "verifier", SessionID: "session-1", RunID: "run-2"})

	execute := func(ctx context.Context, name string, input any, target any) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Execute(ctx, name, raw, runtime)
		if err != nil || result.IsError {
			t.Fatalf("%s result=%+v err=%v", name, result, err)
		}
		if target != nil {
			if err := json.Unmarshal(result.Data, target); err != nil {
				t.Fatalf("decode %s: %v", name, err)
			}
		}
	}

	execute(agentCtx, "lifecycle.project", map[string]any{"action": "start", "name": "Example"}, nil)
	var question planning.Question
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "add_question", "prompt": "Who uses it?"}, &question)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "answer_question", "question_id": question.ID, "answer": "Operators"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "save_brief", "body": "Build the lifecycle"}, nil)
	execute(agentCtx, "lifecycle.project", map[string]any{"action": "approve"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "project", "scope": "workspace", "summary": "Go and SQLite", "complete": true}, nil)
	var batch planning.BacklogBatch
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "draft", "items": []map[string]any{{"title": "Build feature"}}}, &batch)
	execute(agentCtx, "lifecycle.backlog", map[string]any{"action": "approve", "batch_id": batch.ID}, nil)
	proposal := planning.MilestoneProposal{Title: "Release", DoneWhen: "verified", BacklogItemIDs: []string{batch.Items[0].ID}}
	var storedProposal planning.MilestoneProposal
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "propose", "proposal": proposal}, &storedProposal)
	var milestone planning.Milestone
	execute(agentCtx, "lifecycle.milestone", map[string]any{"action": "confirm", "proposal_id": storedProposal.ID}, &milestone)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "start", "summary": "Research started"}, nil)
	execute(agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": milestone.ID, "scope": "complete", "summary": "Research complete", "complete": true}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"milestone_id": milestone.ID, "phases": []map[string]any{{"title": "Core"}}}, nil)
	execute(agentCtx, "lifecycle.roadmap", map[string]any{"action": "approve", "milestone_id": milestone.ID}, nil)
	var phase planning.Phase
	execute(agentCtx, "lifecycle.phase", map[string]any{"milestone_id": milestone.ID, "tasks": []map[string]any{{
		"title": "Implement", "acceptance_criteria": []string{"works"},
		"checks": []map[string]any{{"name": "unit", "command": []string{"echo", "ok"}}},
	}}}, &phase)
	var claimed planning.ClaimedTask
	execute(agentCtx, "lifecycle.task", map[string]any{"action": "claim"}, &claimed)
	evidence := []map[string]any{{"kind": "test", "content": "passed"}}
	execute(agentCtx, "lifecycle.task", map[string]any{"action": "settle", "attempt_id": claimed.Attempt.ID, "summary": "implemented", "evidence": evidence}, nil)

	raw, err := json.Marshal(map[string]any{"action": "task", "task_id": claimed.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := registry.Execute(verifierCtx, "lifecycle.checks", raw, runtime)
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.checks result=%+v err=%v", result, err)
	}
	if len(runtime.calls) != 2 {
		t.Fatalf("Run calls=%d, want 2", len(runtime.calls))
	}
	if got := runtime.calls[0].command; !slices.Equal(got, []string{"echo", "fmt"}) {
		t.Fatalf("first command=%v, want [echo fmt]", got)
	}
	if got := runtime.calls[1].command; !slices.Equal(got, []string{"echo", "ok"}) {
		t.Fatalf("second command=%v, want [echo ok]", got)
	}
	var payload map[string]any
	if err := json.Unmarshal(result.Data, &payload); err != nil {
		t.Fatal(err)
	}
	report, ok := payload["check_report"].(map[string]any)
	if !ok {
		t.Fatalf("check_report missing: %s", result.Data)
	}
	if result.Checks == nil || result.Checks.Passed != 2 {
		t.Fatal(result.Checks)
	}
	if report["all_pass"] != true || report["all_ran"] != true || report["skipped"] != false {
		t.Fatalf("check_report=%v", report)
	}
	items, ok := report["evidence"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("evidence=%v", report["evidence"])
	}
	first, ok := items[0].(map[string]any)
	if !ok || first["kind"] != "check" {
		t.Fatalf("first evidence=%v", items[0])
	}
}

type verifyTaskEnv struct {
	service     planning.API
	registry    *tool.Registry
	runtime     *countingRuntime
	agentCtx    context.Context
	verifierCtx context.Context
	claimed     planning.ClaimedTask
	milestone   planning.Milestone
}

func (e verifyTaskEnv) execute(t *testing.T, ctx context.Context, name string, input any, target any) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.registry.Execute(ctx, name, raw, e.runtime)
	if err != nil || result.IsError {
		t.Fatalf("%s result=%+v err=%v", name, result, err)
	}
	if target != nil {
		if err := json.Unmarshal(result.Data, target); err != nil {
			t.Fatalf("decode %s: %v", name, err)
		}
	}
}

func bootstrapVerifyTask(t *testing.T, catalog *specloop.Catalog, taskChecks []map[string]any) verifyTaskEnv {
	t.Helper()
	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	env := verifyTaskEnv{
		service:     service,
		registry:    tool.NewRegistry(),
		runtime:     &countingRuntime{workspace: t.TempDir()},
		agentCtx:    authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"}),
		verifierCtx: authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "verifier", SessionID: "session-1", RunID: "run-2"}),
	}
	Register(env.registry, func(context.Context) (planning.API, error) { return service, nil }, catalog)
	task := map[string]any{"title": "Implement", "acceptance_criteria": []string{"works"}}
	if taskChecks != nil {
		task["checks"] = taskChecks
	}
	env.execute(t, env.agentCtx, "lifecycle.project", map[string]any{"action": "start", "name": "Example"}, nil)
	var question planning.Question
	env.execute(t, env.agentCtx, "lifecycle.project", map[string]any{"action": "add_question", "prompt": "Who uses it?"}, &question)
	env.execute(t, env.agentCtx, "lifecycle.project", map[string]any{"action": "answer_question", "question_id": question.ID, "answer": "Operators"}, nil)
	env.execute(t, env.agentCtx, "lifecycle.project", map[string]any{"action": "save_brief", "body": "Build the lifecycle"}, nil)
	env.execute(t, env.agentCtx, "lifecycle.project", map[string]any{"action": "approve"}, nil)
	env.execute(t, env.agentCtx, "lifecycle.research", map[string]any{"action": "project", "scope": "workspace", "summary": "Go and SQLite", "complete": true}, nil)
	var batch planning.BacklogBatch
	env.execute(t, env.agentCtx, "lifecycle.backlog", map[string]any{"action": "draft", "items": []map[string]any{{"title": "Build feature"}}}, &batch)
	env.execute(t, env.agentCtx, "lifecycle.backlog", map[string]any{"action": "approve", "batch_id": batch.ID}, nil)
	proposal := planning.MilestoneProposal{Title: "Release", DoneWhen: "verified", BacklogItemIDs: []string{batch.Items[0].ID}}
	var storedProposal planning.MilestoneProposal
	env.execute(t, env.agentCtx, "lifecycle.milestone", map[string]any{"action": "propose", "proposal": proposal}, &storedProposal)
	env.execute(t, env.agentCtx, "lifecycle.milestone", map[string]any{"action": "confirm", "proposal_id": storedProposal.ID}, &env.milestone)
	env.execute(t, env.agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": env.milestone.ID, "scope": "start", "summary": "Research started"}, nil)
	env.execute(t, env.agentCtx, "lifecycle.research", map[string]any{"action": "milestone", "milestone_id": env.milestone.ID, "scope": "complete", "summary": "Research complete", "complete": true}, nil)
	env.execute(t, env.agentCtx, "lifecycle.roadmap", map[string]any{"milestone_id": env.milestone.ID, "phases": []map[string]any{{"title": "Core"}}}, nil)
	env.execute(t, env.agentCtx, "lifecycle.roadmap", map[string]any{"action": "approve", "milestone_id": env.milestone.ID}, nil)
	var phase planning.Phase
	env.execute(t, env.agentCtx, "lifecycle.phase", map[string]any{"milestone_id": env.milestone.ID, "tasks": []map[string]any{task}}, &phase)
	env.execute(t, env.agentCtx, "lifecycle.task", map[string]any{"action": "claim"}, &env.claimed)
	evidence := []map[string]any{{"kind": "test", "content": "passed"}}
	env.execute(t, env.agentCtx, "lifecycle.task", map[string]any{"action": "settle", "attempt_id": env.claimed.Attempt.ID, "summary": "implemented", "evidence": evidence}, nil)
	return env
}

func decodeCheckReport(t *testing.T, data json.RawMessage) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	report, ok := payload["check_report"].(map[string]any)
	if !ok {
		t.Fatalf("check_report missing: %s", data)
	}
	return report
}

func TestChecksEmptyUnionSkipsRun(t *testing.T) {
	env := bootstrapVerifyTask(t, nil, nil)
	raw, err := json.Marshal(map[string]any{"action": "task", "task_id": env.claimed.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := env.registry.Execute(env.verifierCtx, "lifecycle.checks", raw, env.runtime)
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.checks result=%+v err=%v", result, err)
	}
	if result.Checks == nil || result.Checks.Passed != 0 {
		t.Fatal(result.Checks)
	}
	if len(env.runtime.calls) != 0 {
		t.Fatalf("Run calls=%d, want 0", len(env.runtime.calls))
	}
	report := decodeCheckReport(t, result.Data)
	if report["task_id"] != env.claimed.Task.ID || report["skipped"] != true || report["all_pass"] != false || report["all_ran"] != false {
		t.Fatalf("check_report=%v", report)
	}
	items, ok := report["evidence"].([]any)
	if !ok || items == nil {
		t.Fatalf("evidence must be an array, got %v", report["evidence"])
	}
}

func TestChecksMilestoneForStageOnly(t *testing.T) {
	packDir := t.TempDir()
	yaml := "checks:\n  - id: gofmt\n    argv: [echo, fmt]\n    stage: both\n  - id: produce-only\n    argv: [echo, produce]\n    stage: produce\n"
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	env := bootstrapVerifyTask(t, cat, []map[string]any{{"name": "unit", "command": []string{"echo", "ok"}}})
	evidence := []map[string]any{{"kind": "test", "content": "passed"}}
	env.execute(t, env.verifierCtx, "lifecycle.verify", map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": evidence,
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": true, "all_ran": true, "skipped": false},
	}, nil)
	raw, err := json.Marshal(map[string]any{"action": "milestone", "milestone_id": env.milestone.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := env.registry.Execute(env.verifierCtx, "lifecycle.checks", raw, env.runtime)
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.checks result=%+v err=%v", result, err)
	}
	if len(env.runtime.calls) != 1 {
		t.Fatalf("Run calls=%d, want 1", len(env.runtime.calls))
	}
	if got := env.runtime.calls[0].command; !slices.Equal(got, []string{"echo", "fmt"}) {
		t.Fatalf("command=%v, want [echo fmt]", got)
	}
	report := decodeCheckReport(t, result.Data)
	if report["milestone_id"] != env.milestone.ID || report["task_id"] != nil {
		t.Fatal(report)
	}
	for _, call := range env.runtime.calls {
		if slices.Equal(call.command, []string{"echo", "ok"}) {
			t.Fatalf("milestone checks included task argv %v", call.command)
		}
	}
}

func TestChecksTaskNameCannotReplaceCatalog(t *testing.T) {
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte("checks:\n  - id: unit\n    argv: [echo, catalog]\n    stage: both\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	env := bootstrapVerifyTask(t, cat, []map[string]any{{"name": "unit", "command": []string{"echo", "task"}}})
	raw, err := json.Marshal(map[string]any{"action": "task", "task_id": env.claimed.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	result, err := env.registry.Execute(env.verifierCtx, "lifecycle.checks", raw, env.runtime)
	if err == nil && !result.IsError || len(env.runtime.calls) != 0 {
		t.Fatalf("conflict result=%+v err=%v calls=%d", result, err, len(env.runtime.calls))
	}
}

func TestChecksWrongActionErrors(t *testing.T) {
	service, err := planning.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	registry := tool.NewRegistry()
	Register(registry, func(context.Context) (planning.API, error) { return service, nil }, nil)
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "verifier", SessionID: "session-1", RunID: "run-1"})
	raw, err := json.Marshal(map[string]any{"action": "other"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := registry.Execute(ctx, "lifecycle.checks", raw, &countingRuntime{workspace: t.TempDir()})
	if err == nil || !result.IsError || !strings.Contains(result.Content, "action must be task or milestone") {
		t.Fatalf("result=%+v err=%v, want action must be task or milestone", result, err)
	}
}

func loadStageBothCatalog(t *testing.T) *specloop.Catalog {
	t.Helper()
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte("checks:\n  - id: gofmt\n    argv: [echo, fmt]\n    stage: both\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func inspectEvidence() []map[string]any {
	return []map[string]any{{"kind": "test", "content": "passed"}}
}

func executeVerify(t *testing.T, env verifyTaskEnv, input any) (tool.Result, error) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return env.registry.Execute(env.verifierCtx, "lifecycle.verify", raw, env.runtime)
}

func assertRefusePass(t *testing.T, result tool.Result, err error) {
	t.Helper()
	if err == nil || !result.IsError || !strings.Contains(result.Content, "verify-stage checks missing, unrun, or failed") {
		t.Fatalf("result=%+v err=%v, want refuse-pass", result, err)
	}
	if !ferr.IsKind(err, ferr.KindLifecycle) {
		t.Fatalf("err=%v, want ferr.Lifecycle", err)
	}
	var fe *ferr.Error
	if !errors.As(err, &fe) || fe.Code != "checks" {
		t.Fatalf("err=%v, want ferr.Lifecycle checks", err)
	}
}

func assertTaskStatus(t *testing.T, env verifyTaskEnv, want planning.TaskStatus) {
	t.Helper()
	tasks, err := env.service.ListTasks(context.Background(), env.claimed.Task.PhaseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks=%+v", tasks)
	}
	if tasks[0].Status != want {
		t.Fatalf("task status=%s, want %s", tasks[0].Status, want)
	}
}

func TestVerifyPassRefusesMissingCheckReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
	})
	assertRefusePass(t, result, err)
	assertTaskStatus(t, env, planning.TaskImplemented)
}

func TestVerifyPassRefusesOtherTaskReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": "other", "all_pass": true, "all_ran": true, "skipped": false},
	})
	assertRefusePass(t, result, err)
	assertTaskStatus(t, env, planning.TaskImplemented)
}

func TestVerifyPassRefusesFailedReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": false, "all_ran": true, "skipped": false},
	})
	assertRefusePass(t, result, err)
	assertTaskStatus(t, env, planning.TaskImplemented)
}

func TestVerifyPassRefusesUnrunReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": true, "all_ran": false, "skipped": false},
	})
	assertRefusePass(t, result, err)
	assertTaskStatus(t, env, planning.TaskImplemented)
}

func TestVerifyPassRefusesSkippedReportWhenRequired(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": false, "all_ran": false, "skipped": true},
	})
	assertRefusePass(t, result, err)
	assertTaskStatus(t, env, planning.TaskImplemented)
}

func TestVerifyPassAcceptsAllPassReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": true, "all_ran": true, "skipped": false},
	})
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.verify result=%+v err=%v", result, err)
	}
	assertTaskStatus(t, env, planning.TaskVerified)
}

func TestVerifyPassWithoutReportWhenCatalogEmpty(t *testing.T) {
	env := bootstrapVerifyTask(t, nil, nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
	})
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.verify result=%+v err=%v", result, err)
	}
	assertTaskStatus(t, env, planning.TaskVerified)
}

func TestVerifyFailDoesNotRequireCheckReport(t *testing.T) {
	env := bootstrapVerifyTask(t, loadStageBothCatalog(t), nil)
	result, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "fail",
		"evidence": []map[string]any{{"kind": "check", "content": "gofmt failed"}},
	})
	if err != nil || result.IsError {
		t.Fatalf("lifecycle.verify result=%+v err=%v", result, err)
	}
	assertTaskStatus(t, env, planning.TaskRework)
}

func TestVerifyMilestoneRequiredIgnoresTaskChecks(t *testing.T) {
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte("checks:\n  - id: produce-only\n    argv: [echo, produce]\n    stage: produce\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := specloop.Load(specloop.LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	env := bootstrapVerifyTask(t, cat, []map[string]any{{"name": "unit", "command": []string{"echo", "ok"}}})
	taskResult, err := executeVerify(t, env, map[string]any{
		"action": "task", "task_id": env.claimed.Task.ID, "verdict": "pass", "evidence": inspectEvidence(),
		"check_report": map[string]any{"task_id": env.claimed.Task.ID, "all_pass": true, "all_ran": true, "skipped": false},
	})
	if err != nil || taskResult.IsError {
		t.Fatalf("task verify result=%+v err=%v", taskResult, err)
	}
	result, err := executeVerify(t, env, map[string]any{
		"action": "milestone", "milestone_id": env.milestone.ID, "verdict": "pass", "evidence": inspectEvidence(),
	})
	if err != nil || result.IsError {
		t.Fatalf("milestone verify result=%+v err=%v", result, err)
	}
}
