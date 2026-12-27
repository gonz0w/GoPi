package eval

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEvaluateIsCanonicalAndDeterministic(t *testing.T) {
	corpus := Corpus{
		SchemaVersion: SchemaVersion,
		Name:          "tiny",
		Cases: []Case{
			{
				ID: "z-case", Task: "find both", TokenBudget: 20,
				RelevantFiles:   []string{"b.py", "a.go"},
				RelevantSymbols: []Symbol{{Path: "b.py", Name: "worker"}},
			},
			{
				ID: "a-case", Task: "find one", TokenBudget: 10,
				RelevantFiles: []string{"c.ts"},
			},
		},
	}
	retrieve := func(_ context.Context, c Case) (Selection, error) {
		if c.ID == "a-case" {
			return Selection{Tokens: 4, Files: []string{"c.ts"}}, nil
		}
		return Selection{
			Tokens:  8,
			Files:   []string{"b.py", "a.go", "b.py"},
			Symbols: []Symbol{{Path: "b.py", Name: "worker"}},
		}, nil
	}

	first, err := Evaluate(context.Background(), corpus, retrieve)
	if err != nil {
		t.Fatal(err)
	}
	corpus.Cases[0], corpus.Cases[1] = corpus.Cases[1], corpus.Cases[0]
	second, err := Evaluate(context.Background(), corpus, retrieve)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, err := MarshalReport(first)
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, err := MarshalReport(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("report changed with corpus order:\n%s\n%s", firstJSON, secondJSON)
	}
	if first.DeterminismHash != second.DeterminismHash || !strings.HasPrefix(first.DeterminismHash, "sha256:") {
		t.Fatalf("unstable determinism hashes: %q %q", first.DeterminismHash, second.DeterminismHash)
	}
	if first.FileRecall != (Recall{Relevant: 3, Matched: 3, Value: 1}) {
		t.Fatalf("file recall = %+v", first.FileRecall)
	}
	if first.SymbolRecall != (Recall{Relevant: 1, Matched: 1, Value: 1}) {
		t.Fatalf("symbol recall = %+v", first.SymbolRecall)
	}
	if strings.Index(string(firstJSON), `"id": "a-case"`) > strings.Index(string(firstJSON), `"id": "z-case"`) {
		t.Fatalf("cases are not sorted:\n%s", firstJSON)
	}
}

func TestEvaluateRejectsOverBudgetSelection(t *testing.T) {
	corpus := Corpus{SchemaVersion: SchemaVersion, Name: "budget", Cases: []Case{{
		ID: "only", Task: "task", TokenBudget: 4, RelevantFiles: []string{"a.go"},
	}}}
	_, err := Evaluate(context.Background(), corpus, func(context.Context, Case) (Selection, error) {
		return Selection{Tokens: 5}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "used 5 tokens, budget is 4") {
		t.Fatalf("error = %v", err)
	}
}

func TestBundledCorpusMatchesMultiLanguageFixture(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	file, err := os.Open(filepath.Join(root, "eval", "corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	corpus, err := LoadCorpus(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 2 {
		t.Fatalf("case count = %d", len(corpus.Cases))
	}

	extensions := map[string]bool{}
	for _, c := range corpus.Cases {
		for _, symbol := range c.RelevantSymbols {
			fixturePath := filepath.Join(root, "eval", "testdata", "tiny", filepath.FromSlash(symbol.Path))
			content, err := os.ReadFile(fixturePath)
			if err != nil {
				t.Fatalf("%s: %v", symbol.Path, err)
			}
			if !strings.Contains(string(content), symbol.Name) {
				t.Errorf("%s does not contain symbol %q", symbol.Path, symbol.Name)
			}
			extensions[filepath.Ext(symbol.Path)] = true
		}
	}
	for _, extension := range []string{".go", ".py", ".ts"} {
		if !extensions[extension] {
			t.Errorf("fixture has no labeled %s symbol", extension)
		}
	}
}
