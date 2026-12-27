package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/agent"
	"forge/internal/codeintel"
	"forge/internal/eval"
	"forge/internal/graph"
	"forge/internal/model"
	"forge/internal/pack"
	"forge/internal/policy"
)

func TestInterviewFirstRequest(t *testing.T) {
	mdl := &model.Fake{Turns: [][]model.ModelEvent{{{Type: model.CompletedEvent}}}}
	rt, _ := testRuntime(t, mdl)
	defer rt.Close()
	registry, err := pack.Load("../../packs")
	if err != nil {
		t.Fatal(err)
	}
	rt.Packs = registry
	registry.MergeInto(rt.Cfg)
	root := rt.Cfg.Runtime.Workspace
	rt.Policies = policy.New(rt.Cfg.Policies, root)
	rt.Intel = codeintel.Load(root)
	for name, body := range map[string]string{"main.go": "package p\nfunc SecretName(){}", "main_test.go": "package p", "Makefile": "test check: build\n\t@echo PRIVATE_RECIPE\nprivate_target:\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := rt.Cfg.Agents["interviewer"]
	rt.Agents.Register(agent.Agent{Name: "interviewer", Model: "fake", Policy: cfg.Policy, SystemPrompt: cfg.SystemPrompt, Tools: cfg.Tools, Skills: cfg.Skills})
	ctx := graph.WithExecution(t.Context(), graph.ExecutionInfo{RunID: "r", SessionID: "s"})
	if _, err := rt.runNamedAgent(ctx, "interviewer", "Begin"); err != nil {
		t.Fatal(err)
	}
	if len(mdl.Last.Tools) != 0 || len(mdl.Last.Messages) != 2 {
		t.Fatal(mdl.Last)
	}
	prefix := mdl.Last.Messages[0].Content
	skill, _ := registry.Skill("interviewing")
	for _, want := range []string{skill.ID, skill.Description, skill.Prompt, `"go":2`, `"test_files":1`, `"make_targets":["check","test"]`} {
		if want == "" || !strings.Contains(prefix, want) {
			t.Fatalf("missing %q in %q", want, prefix)
		}
	}
	for _, bad := range []string{"PRIVATE_RECIPE", "private_target", "SecretName", "main_test.go"} {
		if strings.Contains(prefix, bad) {
			t.Fatal(prefix)
		}
	}
}

func TestPlanningSkillSelection(t *testing.T) {
	rt, _ := testRuntime(t, &model.Fake{})
	defer rt.Close()
	registry, err := pack.Load("../../packs")
	if err != nil {
		t.Fatal(err)
	}
	rt.Packs = registry
	registry.MergeInto(rt.Cfg)
	primary, _ := registry.Skill("phase-planning")
	extra, _ := registry.Skill("technical-prose")
	rt.Agents.Register(agent.Agent{Name: "phase-planner", Model: "fake", Skills: rt.Cfg.Agents["phase-planner"].Skills})
	ag, _, err := rt.resolveAgentModel("phase-planner")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ag.SystemPrompt, primary.Prompt) || strings.Contains(ag.SystemPrompt, extra.Prompt) || !strings.Contains(ag.SystemPrompt, extra.Description) {
		t.Fatal("wrong skill bodies or missing description")
	}

	// A synthetic paired win exercises the positive path. It never ships as evidence.
	report := func(n int) eval.Report {
		r := eval.Recall{Relevant: 2, Matched: n, Value: float64(n) / 2}
		return eval.Report{Corpus: "paired", FileRecall: r, SymbolRecall: r, Cases: []eval.CaseReport{{ID: "a", TokenBudget: 1024, FileRecall: r, SymbolRecall: r}}}
	}
	score := func(name string, n int64) *eval.ReliabilityScore {
		return &eval.ReliabilityScore{Strategy: name, Runs: 2, WorkflowCompletion: eval.Ratio{Numerator: n, Denominator: 2, Value: float64(n) / 2}}
	}
	want := ag.SystemPrompt + "\n\n" + extra.Prompt
	key := rt.candidateKey(ag, extra.ID, extra.Prompt)
	rt.skillEvidence = skillEvidence{key: {HermeticPacked: report(1), HermeticSkill: report(2), Live: eval.LiveGate{Status: eval.LiveScored}, LivePacked: score(eval.StrategyPacked, 1), LiveSkill: score(eval.StrategyPackedSkill, 2)}}
	selected, _, err := rt.resolveAgentModel(ag.Name)
	if err != nil || selected.SystemPrompt != want || len(selected.Tools) != 0 {
		t.Fatal("paired win did not select exactly one extra body", err)
	}
	changed := agent.Agent{Name: ag.Name, Model: ag.Model, Skills: ag.Skills, SystemPrompt: "different prompt"}
	rt.applySkills(&changed)
	if strings.Contains(changed.SystemPrompt, extra.Prompt) {
		t.Fatal("stale evidence attached")
	}
}
