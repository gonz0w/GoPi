package eval

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLiveGateNotRunWhenMissing(t *testing.T) {
	for _, results := range [][]WorkflowResult{nil, {}} {
		gate, report, err := ScoreLive(results)
		if err != nil {
			t.Fatalf("ScoreLive(%v): %v", results, err)
		}
		if gate.Status != LiveNotRun {
			t.Fatalf("Status = %q, want %q", gate.Status, LiveNotRun)
		}
		if gate.PackedWins {
			t.Fatal("PackedWins true for missing observations")
		}
		if len(report.Strategies) != 0 {
			t.Fatalf("Strategies = %+v, want empty", report.Strategies)
		}
	}
}

func TestLiveGateNavigationAndNotRun(t *testing.T) {
	nav := []WorkflowResult{
		{
			SchemaVersion: WorkflowResultSchemaVersion,
			ID:            "dumped-1",
			Strategy:      "dumped",
			Completed:     true,
			ToolCalls: []WorkflowToolCall{
				{Name: "files.read", Advertised: true, Outcome: ToolCallValid},
			},
			Turns: 1, InputTokens: 10, DurationMillis: 100,
		},
		{
			SchemaVersion: WorkflowResultSchemaVersion,
			ID:            "packed-1",
			Strategy:      "packed",
			Completed:     true,
			ToolCalls: []WorkflowToolCall{
				{Name: "code.outline", Advertised: true, Outcome: ToolCallValid},
			},
			Turns: 1, InputTokens: 10, DurationMillis: 100,
		},
	}
	gate, report, err := ScoreLive(nav)
	if err != nil {
		t.Fatal(err)
	}
	if gate.Status != LiveScored {
		t.Fatalf("Status = %q, want %q", gate.Status, LiveScored)
	}
	if gate.PackedWins {
		t.Fatal("PackedWins true when packed used code.outline")
	}
	if len(report.Strategies) != 2 {
		t.Fatalf("Strategies = %+v", report.Strategies)
	}

	win := []WorkflowResult{
		{
			SchemaVersion: WorkflowResultSchemaVersion,
			ID:            "dumped-1",
			Strategy:      "dumped",
			Completed:     false,
			Turns:         1, InputTokens: 10, DurationMillis: 100,
		},
		{
			SchemaVersion: WorkflowResultSchemaVersion,
			ID:            "packed-1",
			Strategy:      "packed",
			Completed:     true,
			Turns:         1, InputTokens: 10, DurationMillis: 100,
		},
	}
	gate, _, err = ScoreLive(win)
	if err != nil {
		t.Fatal(err)
	}
	if gate.Status != LiveScored {
		t.Fatalf("Status = %q, want %q", gate.Status, LiveScored)
	}
	if !gate.PackedWins {
		t.Fatal("PackedWins false when packed completed and dumped did not")
	}

	gate, _, err = ScoreLive([]WorkflowResult{{
		SchemaVersion: WorkflowResultSchemaVersion,
		ID:            "",
		Strategy:      "packed",
	}})
	if err == nil {
		t.Fatal("empty ID: expected error")
	}
	if gate.Status != LiveNotRun {
		t.Fatalf("invalid Status = %q, want %q", gate.Status, LiveNotRun)
	}
	if gate.PackedWins {
		t.Fatal("PackedWins true for invalid observation")
	}
}

func TestSkillAttachFailClosed(t *testing.T) {
	higherSkill := Report{
		FileRecall:   Recall{Relevant: 2, Matched: 2, Value: 1},
		SymbolRecall: Recall{Relevant: 2, Matched: 2, Value: 1},
	}
	lowerPacked := Report{
		FileRecall:   Recall{Relevant: 2, Matched: 1, Value: 0.5},
		SymbolRecall: Recall{Relevant: 2, Matched: 1, Value: 0.5},
	}

	for _, r := range []*Report{&higherSkill, &lowerPacked} {
		r.Corpus = "tiny"
		r.Cases = []CaseReport{{ID: "example", TokenBudget: 128, FileRecall: r.FileRecall, SymbolRecall: r.SymbolRecall}}
	}
	got := SkillAttach(SkillAttachEvidence{
		HermeticPacked: lowerPacked,
		HermeticSkill:  higherSkill,
		Live:           LiveGate{Status: LiveNotRun},
	})
	if got.Attach {
		t.Fatal("Attach true on LiveNotRun")
	}
	if got.Reason != AttachReasonNotRun {
		t.Fatalf("Reason = %q, want %q", got.Reason, AttachReasonNotRun)
	}

	equal := lowerPacked
	livePacked := &ReliabilityScore{Strategy: StrategyPacked, Runs: 10, WorkflowCompletion: Ratio{Numerator: 5, Denominator: 10, Value: 0.5}}
	liveSkillEqual := &ReliabilityScore{Strategy: StrategyPackedSkill, Runs: 10, WorkflowCompletion: Ratio{Numerator: 5, Denominator: 10, Value: 0.5}}
	got = SkillAttach(SkillAttachEvidence{
		HermeticPacked: equal,
		HermeticSkill:  equal,
		Live:           LiveGate{Status: LiveScored},
		LivePacked:     livePacked,
		LiveSkill:      liveSkillEqual,
	})
	if got.Attach {
		t.Fatal("Attach true on equal recall")
	}
	if got.Reason != AttachReasonPackedOnlyWins {
		t.Fatalf("Reason = %q, want %q", got.Reason, AttachReasonPackedOnlyWins)
	}

	liveSkillWin := &ReliabilityScore{Strategy: StrategyPackedSkill, Runs: 10, WorkflowCompletion: Ratio{Numerator: 8, Denominator: 10, Value: 0.8}}
	got = SkillAttach(SkillAttachEvidence{
		HermeticPacked: lowerPacked,
		HermeticSkill:  higherSkill,
		Live:           LiveGate{Status: LiveScored},
		LivePacked:     livePacked,
		LiveSkill:      liveSkillWin,
	})
	if !got.Attach {
		t.Fatal("Attach false on dual-oracle win")
	}
	ev := SkillAttachEvidence{HermeticPacked: lowerPacked, HermeticSkill: higherSkill, Live: LiveGate{Status: LiveScored}, LivePacked: livePacked, LiveSkill: liveSkillEqual}
	if SkillAttach(ev).Attach {
		t.Fatal("completion tie accepted")
	}
	ev.LiveSkill = liveSkillWin
	ev.HermeticSkill.Cases[0].TokenBudget++
	if SkillAttach(ev).Attach {
		t.Fatal("different budgets accepted")
	}
	if got.Reason != AttachReasonSkillWins {
		t.Fatalf("Reason = %q, want %q", got.Reason, AttachReasonSkillWins)
	}
}

func TestSkillRejectsMissingCounts(t *testing.T) {
	high := Recall{Relevant: 2, Matched: 2, Value: 1}
	ev := SkillAttachEvidence{HermeticSkill: Report{FileRecall: high, SymbolRecall: high}, Live: LiveGate{Status: LiveScored}, LivePacked: &ReliabilityScore{Strategy: StrategyPacked}, LiveSkill: &ReliabilityScore{Strategy: StrategyPackedSkill, WorkflowCompletion: Ratio{Value: 1}}}
	if SkillAttach(ev).Attach {
		t.Fatal("missing baseline and uncounted completion granted a win")
	}
}

func TestProductYAMLModelDefault(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))

	var agents []string
	for _, pattern := range []string{
		filepath.Join(root, "packs", "*", "agents", "*.yaml"),
		filepath.Join(root, "agents", "*.yaml"),
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, matches...)
	}
	if len(agents) == 0 {
		t.Fatal("no agent YAML found")
	}
	for _, path := range agents {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Model string `yaml:"model"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if doc.Model != "default" {
			t.Errorf("%s: model = %q, want default", path, doc.Model)
		}
	}

	workflows, err := filepath.Glob(filepath.Join(root, "packs", "*", "workflows", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(workflows) == 0 {
		t.Fatal("no workflow YAML found")
	}
	for _, path := range workflows {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if _, hasModel := doc["model"]; hasModel {
			t.Errorf("%s: unexpected model key", path)
		}
	}

	_, err = LoadCorpus(strings.NewReader(`{
  "schema_version": 1,
  "name": "tiny",
  "model": "pinned",
  "cases": [{"id": "only", "task": "t", "token_budget": 8, "relevant_files": ["a.go"]}]
}`))
	if err == nil {
		t.Fatal("LoadCorpus accepted a model field")
	}
}
