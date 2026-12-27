package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
	"forge/internal/specloop"
	"forge/internal/tool"
)

type replayCheck struct {
	roleCheck
	output string
	runs   int
}

func (r *replayCheck) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	r.runs++
	if r.runs == 1 {
		return tool.ExecResult{ExitCode: 1, Stderr: r.output}, nil
	}
	return tool.ExecResult{}, nil
}

type replayPlanner struct{}

func (replayPlanner) SettleAttempt(context.Context, planning.Actor, planning.AttemptSettlement) (planning.Attempt, error) {
	return planning.Attempt{}, nil
}
func (replayPlanner) BlockAttempt(context.Context, planning.Actor, planning.AttemptBlock) (planning.Attempt, error) {
	return planning.Attempt{}, nil
}

func TestClaimReplay(t *testing.T) {
	ctx := authz.WithPrincipal(t.Context(), authz.Principal{RunID: "r", SessionID: "s", AgentID: "executor"})
	ctx = graph.WithExecution(ctx, graph.ExecutionInfo{RunID: "r", SessionID: "s"})
	var requests [][]model.Message
	mdl := &model.Fake{Handler: func(req model.Request) []model.ModelEvent {
		requests = append(requests, req.Messages)
		return []model.ModelEvent{{Type: model.TextDelta, Text: "done"}, {Type: model.CompletedEvent}}
	}}
	rt, _ := testRuntime(t, mdl)
	root := rt.Cfg.Runtime.Workspace
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	rt.Agents.Register(agent.Agent{Name: "executor", Model: "fake", Policy: "allowed", SystemPrompt: "Implement"})
	rt.Policies = policy.New(map[string]config.Policy{"allowed": {Filesystem: config.FSRules{Read: []string{"workspace/main.go"}}}}, root)
	write := func(n int) {
		src := fmt.Sprintf("package p\nfunc Quota()int{return helper()+%d}\nfunc helper()int{return 4}\nfunc TestLimit(){\n witness()\n}\nfunc witness(){}\n", n)
		if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(1)
	rt.Intel = codeintel.Load(root)
	if err := rt.Intel.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "idx")}); err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	for i, location := range []string{"./main.go:5:1", "main.go:5", "private.go:1", "main.go:300"} {
		requests = nil
		check := &replayCheck{output: location + ": PRIVATE_OUTPUT"}
		coord := specloop.Coordinator{Planning: replayPlanner{}, RunExecutor: func(ctx context.Context, name, prompt string) (string, error) {
			out, err := rt.runNamedAgent(ctx, name, prompt)
			if err == nil && len(requests) == 1 {
				write(i + 2)
			}
			return out, err
		}}
		claim := planning.ClaimedTask{Task: planning.Task{Title: "Quota", Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "test"}}}}, Attempt: planning.Attempt{ID: fmt.Sprint(i)}}
		result, err := coord.Run(ctx, claim, check)
		if err != nil {
			t.Fatal(err)
		}
		if i >= 2 {
			if result.Status != "blocked" || len(requests) != 1 || check.runs != 1 {
				t.Fatalf("invalid witness %s: %+v %v", location, result, requests)
			}
			continue
		}
		if result.Status != "passed" || len(requests) != 2 || check.runs != 2 {
			t.Fatalf("%+v %v", result, requests)
		}
		first, second := requests[0], requests[1]
		if len(second) != len(first)+1 || !reflect.DeepEqual(first, second[:len(first)]) || !strings.Contains(first[0].Content, fmt.Sprintf("helper()+%d", i+1)) {
			t.Fatalf("prefix: %+v", requests)
		}
		delta := second[len(first)].Content
		for _, want := range []string{"main.go:5", "TestLimit", "func witness", fmt.Sprintf("helper()+%d", i+2)} {
			if !strings.Contains(delta, want) {
				t.Fatalf("missing %s: %s", want, delta)
			}
		}
		if strings.Contains(delta, "func helper") || strings.Contains(delta, "PRIVATE_OUTPUT") {
			t.Fatal(delta)
		}
	}
}

func TestRecentPairs(t *testing.T) {
	calls := make([]model.ToolCall, 6)
	messages := []model.Message{{Role: "user"}, {Role: "assistant", ToolCalls: calls, Reasoning: "omit"}}
	for i := range calls {
		calls[i] = model.ToolCall{ID: fmt.Sprint(i), Name: "write"}
		messages = append(messages, model.Message{Role: "tool", Name: "write", ToolCallID: calls[i].ID})
	}
	got, n := recentPairs(messages, 100)
	if n != 2 || len(got) != 5 || got[0].Reasoning != "" || !reflect.DeepEqual(got[0].ToolCalls, calls[2:]) || !reflect.DeepEqual(got[1:], messages[4:]) {
		t.Fatal(n, got)
	}
	if got, n := recentPairs(messages, 1); len(got) != 0 || n != 6 {
		t.Fatal(n, got)
	}
}
