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
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/project"
	"forge/internal/session"
	"forge/internal/specloop"
	"forge/internal/tool/files"
)

type spanCounter struct{ trackingModel }

func (*spanCounter) CountTokens(_ context.Context, req model.Request) (int, error) {
	for _, m := range req.Messages {
		if strings.Contains(m.Content, "span_id") {
			return 1 << 24, nil
		}
	}
	return 1, nil
}

func TestExecutorSpan(t *testing.T) {
	ctx := t.Context()
	mdl := &trackingModel{}
	rt, _ := testRuntime(t, mdl)
	root := rt.Cfg.Runtime.Workspace
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	files.Register(rt.Tools, files.Options{})
	ag := agent.Agent{Name: "executor", Policy: "edit", Tools: []string{"files.write"}, LifecycleGated: true}
	rt.Agents.Register(ag)
	rules := config.Policy{Tools: config.ToolRules{Allow: []string{"files.write"}}, Filesystem: config.FSRules{Read: []string{"workspace/**"}, Write: []string{"workspace/main.go"}}}
	rt.Policies = policy.New(map[string]config.Policy{"edit": rules}, root)
	const source = "package p\n// café\nfunc FixQuota() int {return 42}\nfunc Other() {}\n"
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	rt.Intel = codeintel.Load(root)
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Intel.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "i.db")}); err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	svc, m := seedPlanningThroughRoadmap(t, rt)
	_, err = svc.PlanNextPhase(ctx, planning.PhasePlan{MilestoneID: m, Tasks: []planning.PlannedTask{{Title: "FixQuota", AcceptanceCriteria: []string{"limit"}, Checks: []planning.PlannedCheck{{Name: "unit", Command: []string{"go", "version"}}}}}})
	if err != nil {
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
	var firstID string
	var saved context.Context
	coord := specloop.Coordinator{Planning: svc, RunExecutor: func(ctx context.Context, name, prompt string) (string, error) {
		saved = ctx
		trimmed := session.NewChild("p", name, "fake")
		rt.freezeRepositoryContext(ctx, trimmed, ag, &spanCounter{}, prompt)
		if strings.Contains(trimmed.Metadata[repositoryContextKey], "span_id") {
			t.Fatal("exact token budget exceeded")
		}
		if len(specloop.SelectedSpans(ctx)) != 0 {
			t.Fatal("trimmed card registered")
		}
		child := session.NewChild("p", name, "fake")
		rt.freezeRepositoryContext(ctx, child, ag, mdl, prompt)
		var card codeintel.Card
		for _, line := range strings.Split(child.Metadata[repositoryContextKey], "\n") {
			if strings.Contains(line, "func FixQuota") {
				if err := json.Unmarshal([]byte(line), &card); err != nil {
					t.Fatal(err)
				}
			}
		}
		if card.SpanID == "" || card.NodeType != "function_declaration" {
			t.Fatal(card.Text())
		}
		target, err := rt.ResolveExecutorSpan(ctx, card.SpanID)
		if err != nil || target.Path != path || target.NodeType != card.NodeType || source[target.Start:target.End] != "func FixQuota() int {return 42}" {
			t.Fatal(target, err)
		}
		reject := func(c context.Context, id string) {
			t.Helper()
			if _, err := rt.ResolveExecutorSpan(c, id); err == nil {
				t.Fatalf("resolved invalid span %q", id)
			}
		}
		reject(ctx, "unknown")
		reject(authz.WithPrincipal(ctx, authz.Principal{AgentID: "executor", RunID: "other", SessionID: "s"}), card.SpanID)
		if firstID != "" {
			reject(ctx, firstID)
			return "done", nil
		}
		firstID = card.SpanID
		replacement := strings.Replace(source, "func FixQuota() int {return 42}", "var FixQuota = 43", 1)
		if err := os.WriteFile(path, []byte(replacement), 0644); err != nil {
			t.Fatal(err)
		}
		changed, err := rt.repairContext(ctx, ag, &specloop.Fill{Prefix: child.Metadata[repositoryContextKey], Failure: specloop.Location{Path: "main.go", Line: 3}})
		if err != nil || !strings.Contains(changed, "FixQuota") || strings.Contains(changed, "span_id") {
			t.Errorf("replacement declaration: %s %v", changed, err)
		}
		if err := os.WriteFile(path, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		// A diagnostic can add readable context, but never select another target.
		extra, err := rt.repairContext(ctx, ag, &specloop.Fill{Prefix: child.Metadata[repositoryContextKey], Failure: specloop.Location{Path: "main.go", Line: 4}})
		if err != nil || !strings.Contains(extra, "func Other") || strings.Contains(extra, "span_id") || strings.Contains(extra, "func FixQuota") {
			t.Fatal(extra, err)
		}
		original := rt.Policies
		readOnly := rules
		readOnly.Filesystem.Write = nil
		rt.Policies = policy.New(map[string]config.Policy{"edit": readOnly}, root)
		reject(ctx, firstID)
		view := session.NewChild("p", name, "fake")
		rt.freezeRepositoryContext(ctx, view, ag, mdl, prompt)
		if got := view.Metadata[repositoryContextKey]; !strings.Contains(got, "FixQuota") || strings.Contains(got, "span_id") {
			t.Fatal(got)
		}
		rt.Policies = original
		denied := ag
		denied.Tools = nil
		rt.Agents.Register(denied)
		reject(ctx, firstID)
		rt.Agents.Register(ag)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(source, "42", "43", 1)), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		reject(ctx, firstID)
		delta, err := rt.repairContext(ctx, ag, &specloop.Fill{Prefix: child.Metadata[repositoryContextKey], Failure: specloop.Location{Path: "main.go", Line: 3}})
		if err != nil {
			t.Fatal(err)
		}
		_, line, _ := strings.Cut(delta, "\n")
		line, rest, _ := strings.Cut(line, "\n")
		if strings.Contains(rest, "span_id") {
			t.Fatal("read-only context received a span ID")
		}
		var current codeintel.Card
		if err := json.Unmarshal([]byte(line), &current); err != nil || current.SpanID == "" || current.SpanID == firstID {
			t.Fatal(delta, err)
		}
		if _, err := rt.ResolveExecutorSpan(ctx, current.SpanID); err != nil {
			t.Fatal(err)
		}
		t.Run("methods", func(t *testing.T) { testMethodRepair(t, ctx, rt, ag, path) })
		if err := os.WriteFile(path, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		if err := svc.ReleaseClaim(ctx, claim.Claim.ID, planning.Actor{AgentID: "local-user", Human: true}); err != nil {
			t.Fatal(err)
		}
		reject(ctx, firstID)
		return "done", nil
	}}
	if _, err := coord.Run(principal, *claim, roleCheck{}); err == nil {
		t.Fatal("released attempt settled")
	}
	if _, err := rt.ResolveExecutorSpan(saved, firstID); err == nil {
		t.Fatal("expired context resolved")
	}
	claim, err = svc.ClaimNextTask(ctx, actor)
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	claim, err = svc.BeginLoop(ctx, actor, claim.Attempt.ID)
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	if _, err := coord.Run(principal, *claim, roleCheck{}); err != nil {
		t.Fatal(err)
	}
}

func testMethodRepair(t *testing.T, ctx context.Context, rt *Runtime, ag agent.Agent, path string) {
	const methods = "package p\nfunc (A) Read() int {return 1}\nfunc (B) Read() int {return 2}\nfunc TestOther() {}\n"
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(methods)
	cards, err := rt.executorLocator(ctx, ag, false).Materialize(ctx, []codeintel.Symbol{{File: "main.go", Name: "Read", Line: 2}, {File: "main.go", Name: "Read", Line: 3}}, 4000)
	if err != nil || len(cards) != 2 {
		t.Fatal(cards, err)
	}
	fill := &specloop.Fill{Failure: specloop.Location{Path: "main.go", Line: 4}}
	for _, card := range cards {
		if card.SpanID == "" {
			t.Fatal(card)
		}
		specloop.RecordSpan(ctx, card.SpanID, spanRef(card))
		specloop.RecordSnippet(ctx, card.Symbol.File, card.Symbol.Name)
		fill.Prefix += card.Text() + "\n"
	}
	write(strings.Replace(methods, "return 1", "return 100", 1))
	delta, err := rt.repairContext(ctx, ag, fill)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		if _, err := rt.ResolveExecutorSpan(ctx, card.SpanID); err == nil {
			t.Fatal("stale method resolved")
		}
	}
	got := map[string]bool{}
	for _, line := range strings.Split(delta, "\n") {
		var card codeintel.Card
		if !strings.Contains(line, "span_id") {
			continue
		}
		if err := json.Unmarshal([]byte(line), &card); err != nil {
			t.Fatal(err)
		}
		if _, err := rt.ResolveExecutorSpan(ctx, card.SpanID); err != nil {
			t.Fatal(err)
		}
		got[card.Signature] = true
	}
	if len(got) != 2 || !got["func (A) Read() int"] || !got["func (B) Read() int"] {
		t.Errorf("method refresh: %s", delta)
	}
	write(strings.Replace(methods, "(A)", "(C)", 1))
	fill.Failure.Line = 2
	delta, err = rt.repairContext(ctx, ag, fill)
	_, first, _ := strings.Cut(delta, "\n")
	first, _, _ = strings.Cut(first, "\n")
	if err != nil || !strings.Contains(first, "(C)") || strings.Contains(first, "span_id") {
		t.Errorf("receiver replacement: %s %v", delta, err)
	}
}
