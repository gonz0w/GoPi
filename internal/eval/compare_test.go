package eval

import (
	"context"
	"strings"
	"testing"
)

func TestCompareUsesFixedBudgetsAndCanonicalStrategyOrder(t *testing.T) {
	corpus := Corpus{SchemaVersion: SchemaVersion, Name: "comparison", Cases: []Case{
		{ID: "large", Task: "find both", TokenBudget: 8, RelevantFiles: []string{"a.go", "b.go"}},
		{ID: "small", Task: "find one", TokenBudget: 4, RelevantFiles: []string{"c.go"}},
	}}
	budgets := map[string][]int{}
	strategies := []ContextStrategy{
		{Name: "ranked", Retrieve: func(_ context.Context, c Case) (Selection, error) {
			budgets["ranked"] = append(budgets["ranked"], c.TokenBudget)
			return Selection{Tokens: c.TokenBudget, Files: c.RelevantFiles}, nil
		}},
		{Name: "lexical", Retrieve: func(_ context.Context, c Case) (Selection, error) {
			budgets["lexical"] = append(budgets["lexical"], c.TokenBudget)
			return Selection{Tokens: c.TokenBudget / 2, Files: []string{c.RelevantFiles[0]}}, nil
		}},
	}

	report, err := Compare(context.Background(), corpus, strategies)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{report.Strategies[0].Name, report.Strategies[1].Name}; got[0] != "lexical" || got[1] != "ranked" {
		t.Fatalf("strategy order = %v", got)
	}
	for strategy, got := range budgets {
		if len(got) != 2 || got[0] != 8 || got[1] != 4 {
			t.Errorf("%s budgets = %v", strategy, got)
		}
	}
	if report.Strategies[0].Report.FileRecall.Value != 2.0/3.0 {
		t.Fatalf("lexical recall = %+v", report.Strategies[0].Report.FileRecall)
	}
	if report.Strategies[1].Report.FileRecall.Value != 1 {
		t.Fatalf("ranked recall = %+v", report.Strategies[1].Report.FileRecall)
	}
	first, err := MarshalComparison(report)
	if err != nil {
		t.Fatal(err)
	}
	report.Strategies[0], report.Strategies[1] = report.Strategies[1], report.Strategies[0]
	second, err := MarshalComparison(report)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) || !strings.HasPrefix(report.DeterminismHash, "sha256:") {
		t.Fatalf("comparison is not canonical:\n%s\n%s", first, second)
	}
}

func TestCompareRejectsInvalidStrategies(t *testing.T) {
	corpus := Corpus{SchemaVersion: SchemaVersion, Name: "tiny", Cases: []Case{{
		ID: "case", Task: "task", TokenBudget: 2, RelevantFiles: []string{"a.go"},
	}}}
	valid := func(context.Context, Case) (Selection, error) { return Selection{}, nil }
	tests := []struct {
		name       string
		strategies []ContextStrategy
		want       string
	}{
		{name: "empty name", strategies: []ContextStrategy{{Retrieve: valid}}, want: "strategy name is empty"},
		{name: "duplicate", strategies: []ContextStrategy{{Name: "same", Retrieve: valid}, {Name: "same", Retrieve: valid}}, want: `duplicate strategy name "same"`},
		{name: "over budget", strategies: []ContextStrategy{{Name: "large", Retrieve: func(context.Context, Case) (Selection, error) {
			return Selection{Tokens: 3}, nil
		}}}, want: "used 3 tokens, budget is 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compare(context.Background(), corpus, tt.strategies)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
