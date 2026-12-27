package eval

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"forge/internal/codeintel"
	"forge/internal/knowledge"
	"forge/internal/pack"

	"gopkg.in/yaml.v3"
)

type codeAdapter struct {
	catalog *codeintel.Catalog
}

func (a codeAdapter) Generation(ctx context.Context) string {
	if a.catalog == nil {
		return ""
	}
	return a.catalog.Generation(ctx)
}

func (a codeAdapter) Files(ctx context.Context) ([]knowledge.IndexedFile, error) {
	if a.catalog == nil {
		return nil, nil
	}
	files, err := a.catalog.GraphFiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]knowledge.IndexedFile, 0, len(files))
	for _, f := range files {
		meta := knowledge.IndexedFile{Path: f.Path, Language: f.Language, Hash: f.Hash}
		for _, x := range f.Facts {
			meta.Facts = append(meta.Facts, knowledge.CodeFact(x))
		}
		out = append(out, meta)
	}
	return out, nil
}

func (a codeAdapter) Symbols(ctx context.Context) ([]knowledge.CodeSymbol, error) {
	if a.catalog == nil {
		return nil, nil
	}
	symbols, err := a.catalog.Symbols(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]knowledge.CodeSymbol, 0, len(symbols))
	for _, s := range symbols {
		out = append(out, knowledge.CodeSymbol{Name: s.Name, Kind: s.Kind, File: s.File, Line: s.Line})
	}
	return out, nil
}

type fakeLifeSource struct{}

func (fakeLifeSource) Snapshot(context.Context) (knowledge.LifeSnapshot, error) {
	return knowledge.LifeSnapshot{}, nil
}

type tinyWorkspace struct {
	catalog   *codeintel.Catalog
	store     *knowledge.Store
	root      string
	workspace string
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
}

func loadBundledCorpus(t *testing.T) Corpus {
	t.Helper()
	file, err := os.Open(filepath.Join(repoRoot(t), "eval", "corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	corpus, err := LoadCorpus(file)
	if err != nil {
		t.Fatal(err)
	}
	return corpus
}

func openTinyWorkspace(t *testing.T) tinyWorkspace {
	t.Helper()
	ctx := context.Background()
	root := repoRoot(t)
	workspace := filepath.Join(root, "eval", "testdata", "tiny")
	catalog := codeintel.Load(workspace)
	if err := catalog.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(ctx); err != nil {
		_ = catalog.Close()
		t.Fatal(err)
	}
	store, err := knowledge.Open(filepath.Join(t.TempDir(), "knowledge.db"))
	if err != nil {
		_ = catalog.Close()
		t.Fatal(err)
	}
	if err := store.Rebuild(ctx, codeAdapter{catalog: catalog}, fakeLifeSource{}); err != nil {
		_ = catalog.Close()
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close catalog: %v", err)
		}
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return tinyWorkspace{catalog: catalog, store: store, root: root, workspace: workspace}
}

func TestHermeticPackedVsDumpedAdapters(t *testing.T) {
	tw := openTinyWorkspace(t)
	corpus := loadBundledCorpus(t)
	skillPrompt := "attach-candidate\n"
	report, err := Compare(context.Background(), corpus, []ContextStrategy{
		{Name: StrategyDumped, Retrieve: Dumped(tw.catalog)},
		{Name: StrategyPacked, Retrieve: Packed(tw.catalog, tw.store)},
		{Name: StrategyPackedSkill, Retrieve: PackedSkill(Packed(tw.catalog, tw.store), skillPrompt)},
		{Name: StrategyPackedCards, Retrieve: PackedCards(tw.catalog)},
		{Name: StrategyReact, Retrieve: React(tw.workspace)},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{StrategyDumped, StrategyPacked, StrategyPackedSkill, StrategyPackedCards, StrategyReact}
	if len(report.Strategies) != len(wantNames) {
		t.Fatalf("strategies = %d, want %d", len(report.Strategies), len(wantNames))
	}
	for i, name := range wantNames {
		if report.Strategies[i].Name != name {
			t.Fatalf("strategy %d = %q, want %q", i, report.Strategies[i].Name, name)
		}
	}
	if !strings.HasPrefix(report.DeterminismHash, "sha256:") {
		t.Fatalf("determinism hash = %q", report.DeterminismHash)
	}
	for _, strategy := range report.Strategies {
		for _, c := range strategy.Report.Cases {
			if c.Tokens > c.TokenBudget {
				t.Errorf("%s %s tokens %d exceed budget %d", strategy.Name, c.ID, c.Tokens, c.TokenBudget)
			}
		}
	}
	var cards, reactScan []string
	for _, strategy := range report.Strategies {
		if strategy.Name == StrategyPackedCards && len(strategy.Report.Cases) > 0 {
			cards = strategy.Report.Cases[0].Files
		}
		if strategy.Name == StrategyReact && len(strategy.Report.Cases) > 0 {
			reactScan = strategy.Report.Cases[0].Files
		}
	}
	for _, labels := range [][]string{corpus.Cases[0].RelevantFiles, corpus.Cases[1].RelevantFiles} {
		if reflect.DeepEqual(cards, labels) {
			t.Fatalf("packed-cards files copied labels: %v", cards)
		}
	}
	for _, file := range reactScan {
		if strings.Contains(file, "executor.yaml") || file == "code.search" || file == "code.map" {
			t.Fatalf("react selected executor tool name %q", file)
		}
	}
}

func TestHermeticAdaptersAreNotLabelStubs(t *testing.T) {
	tw := openTinyWorkspace(t)
	c := Case{ID: "stub-check", Task: "find", TokenBudget: 128, RelevantFiles: []string{"not-in-index.go"}}
	dumped, err := Dumped(tw.catalog)(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := Packed(tw.catalog, tw.store)(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	labels := []string{"not-in-index.go"}
	if reflect.DeepEqual(dumped.Files, labels) {
		t.Fatalf("dumped files copied labels: %v", dumped.Files)
	}
	if reflect.DeepEqual(packed.Files, labels) {
		t.Fatalf("packed files copied labels: %v", packed.Files)
	}
	cards, err := PackedCards(tw.catalog)(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(cards.Files, labels) {
		t.Fatalf("packed-cards files copied labels: %v", cards.Files)
	}
	reactSel, err := React(tw.workspace)(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(reactSel.Files, labels) {
		t.Fatalf("react files copied labels: %v", reactSel.Files)
	}
}

func TestPackedSkillRespectsBudget(t *testing.T) {
	inner := func(_ context.Context, c Case) (Selection, error) {
		return Selection{Tokens: c.TokenBudget, Files: []string{"extra.go"}}, nil
	}
	longPrompt := strings.Repeat("skill-body ", 80)
	c := Case{ID: "budget-trim", Task: "find", TokenBudget: 32, RelevantFiles: []string{"keep.go"}}
	sel, err := PackedSkill(inner, longPrompt)(context.Background(), c)
	switch {
	case err != nil:
		if !strings.Contains(err.Error(), "used") && !strings.Contains(err.Error(), "uses") {
			t.Fatalf("error = %v, want used/uses", err)
		}
		if !strings.Contains(err.Error(), "budget is") {
			t.Fatalf("error = %v, want budget is", err)
		}
	case sel.Tokens > c.TokenBudget:
		t.Fatalf("tokens %d exceed budget %d", sel.Tokens, c.TokenBudget)
	}

	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "packs", "prime-directive", "skills", "execution.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var skill pack.Skill
	if err := yaml.Unmarshal(raw, &skill); err != nil {
		t.Fatal(err)
	}
	skillTokens := estimatedTextTokens(skill.Prompt)
	execCase := Case{
		ID: "execution-skill", Task: "find", TokenBudget: skillTokens + 64,
		RelevantFiles: []string{"keep.go"},
	}
	execSel, err := PackedSkill(inner, skill.Prompt)(context.Background(), execCase)
	if err != nil {
		t.Fatal(err)
	}
	if execSel.Tokens > execCase.TokenBudget {
		t.Fatalf("execution skill tokens %d exceed budget %d", execSel.Tokens, execCase.TokenBudget)
	}
	if reflect.DeepEqual(execSel.Files, execCase.RelevantFiles) {
		t.Fatalf("packed+skill files copied labels: %v", execSel.Files)
	}
}

func TestSnippetRecallAtCorpusBudgets(t *testing.T) {
	tw := openTinyWorkspace(t)
	corpus := loadBundledCorpus(t)
	run := func(name string, r Retriever) Report {
		t.Helper()
		got, err := Evaluate(t.Context(), corpus, r)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s files %d/%d symbols %d/%d", name, got.FileRecall.Matched, got.FileRecall.Relevant, got.SymbolRecall.Matched, got.SymbolRecall.Relevant)
		return got
	}
	baseline := run("graph", Packed(tw.catalog, tw.store))
	run("snapshot", Dumped(tw.catalog))
	run("names", PackedCards(tw.catalog))
	cards := run("snippets", func(ctx context.Context, c Case) (Selection, error) {
		var sel Selection
		locator := codeintel.Locator{Catalog: tw.catalog, Graph: tw.store, Allow: func(string) bool { return true }}
		got, err := locator.Locate(ctx, c.Task, c.TokenBudget)
		if err != nil {
			return sel, err
		}
		var lines []string
		for _, card := range got {
			lines = append(lines, card.Text())
			sel.Files = appendUnique(sel.Files, card.Symbol.File)
			sel.Symbols = append(sel.Symbols, Symbol{Path: card.Symbol.File, Name: card.Symbol.Name})
		}
		sel.Tokens = estimatedTextTokens(strings.Join(lines, "\n"))
		t.Log(c.ID, sel.Tokens, sel.Symbols)
		return sel, nil
	})
	if cards.FileRecall.Value < baseline.FileRecall.Value || cards.SymbolRecall.Value < baseline.SymbolRecall.Value || cards.SymbolRecall.Value != 1 {
		t.Fatal("snippet recall gate failed")
	}
}

func TestPackedSkillDoesNotSeeAnswers(t *testing.T) {
	c := Case{ID: "hidden", TokenBudget: 20, RelevantFiles: []string{"b.go"}, RelevantSymbols: []Symbol{{Path: "b.go", Name: "B"}}}
	_, err := PackedSkill(func(_ context.Context, in Case) (Selection, error) {
		if len(in.RelevantFiles)+len(in.RelevantSymbols) > 0 || in.TokenBudget != 19 {
			t.Fatalf("unblinded or unbudgeted: %+v", in)
		}
		return Selection{Tokens: 19}, nil
	}, "body")(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
}

func TestTechnicalProseAtCorpusBudgets(t *testing.T) {
	tw := openTinyWorkspace(t)
	corpus := loadBundledCorpus(t)
	registry, err := pack.Load(filepath.Join(repoRoot(t), "packs"))
	if err != nil {
		t.Fatal(err)
	}
	skill, ok := registry.Skill("technical-prose")
	if !ok {
		t.Fatal("missing skill")
	}
	packed := Packed(tw.catalog, tw.store)
	report, err := Evaluate(t.Context(), corpus, packed)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("packed files %d/%d symbols %d/%d", report.FileRecall.Matched, report.FileRecall.Relevant, report.SymbolRecall.Matched, report.SymbolRecall.Relevant)
	for _, c := range corpus.Cases {
		_, err := PackedSkill(packed, skill.Prompt)(t.Context(), c)
		if err != nil && !strings.Contains(err.Error(), "budget is") {
			t.Fatal(err)
		}
		t.Logf("%s skill cost %d budget %d result %v", c.ID, estimatedTextTokens(skill.Prompt), c.TokenBudget, err)
	}
}
