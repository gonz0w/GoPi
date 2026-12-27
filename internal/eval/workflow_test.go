package eval

import (
	"strings"
	"testing"
)

func milliseconds(value int64) *int64 { return &value }

func TestScoreWorkflowResults(t *testing.T) {
	results := []WorkflowResult{
		{SchemaVersion: WorkflowResultSchemaVersion, ID: "b-1", Strategy: "ranked", Completed: true,
			ToolCalls: []WorkflowToolCall{
				{Name: "files.read", Advertised: true, Outcome: ToolCallValid}, {Name: "shell.exec", Outcome: ToolCallInvalid},
			}, RepairCount: 1, Turns: 2, InputTokens: 100, CachedInputTokens: 40, DurationMillis: 500, TTFTMillis: milliseconds(100)},
		{SchemaVersion: WorkflowResultSchemaVersion, ID: "a-2", Strategy: "lexical", ContextOverflow: true,
			Turns: 0, InputTokens: 20, DurationMillis: 50},
		{SchemaVersion: WorkflowResultSchemaVersion, ID: "a-1", Strategy: "lexical", Completed: true,
			ToolCalls: []WorkflowToolCall{{Name: "files.read", Advertised: true, Outcome: ToolCallValid}},
			Turns:     1, InputTokens: 80, DurationMillis: 300},
	}

	report, err := ScoreWorkflowResults(results)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Strategies) != 2 || report.Strategies[0].Strategy != "lexical" || report.Strategies[1].Strategy != "ranked" {
		t.Fatalf("strategies = %+v", report.Strategies)
	}
	lexical := report.Strategies[0]
	if lexical.WorkflowCompletion.Value != 0.5 || lexical.ContextOverflow.Value != 0.5 || lexical.Turns.Value != 0.5 {
		t.Fatalf("lexical score = %+v", lexical)
	}
	if lexical.TTFTMillis.Samples != 0 || lexical.InputTokens.Total != 100 {
		t.Fatalf("lexical timing/tokens = %+v %+v", lexical.TTFTMillis, lexical.InputTokens)
	}
	ranked := report.Strategies[1]
	if ranked.InvalidToolCalls.Value != 0.5 || ranked.UnadvertisedToolCalls.Value != 0.5 {
		t.Fatalf("ranked tool rates = %+v %+v", ranked.InvalidToolCalls, ranked.UnadvertisedToolCalls)
	}
	if ranked.CachedInputRatio.Value != 0.4 || ranked.Repairs.Total != 1 || ranked.TTFTMillis.Value != 100 {
		t.Fatalf("ranked efficiency = %+v", ranked)
	}
}

func TestScoreWorkflowResultsRejectsInvalidObservations(t *testing.T) {
	base := WorkflowResult{SchemaVersion: WorkflowResultSchemaVersion, ID: "run", Strategy: "ranked"}
	tests := []struct {
		name string
		edit func(*WorkflowResult)
		want string
	}{
		{name: "schema", edit: func(r *WorkflowResult) { r.SchemaVersion = 2 }, want: "unsupported schema version"},
		{name: "cached tokens", edit: func(r *WorkflowResult) { r.InputTokens, r.CachedInputTokens = 1, 2 }, want: "cached input tokens exceed"},
		{name: "ttft", edit: func(r *WorkflowResult) { r.DurationMillis, r.TTFTMillis = 1, milliseconds(2) }, want: "TTFT exceeds duration"},
		{name: "completion overflow", edit: func(r *WorkflowResult) { r.Completed, r.ContextOverflow = true, true }, want: "completed result reports context overflow"},
		{name: "outcome", edit: func(r *WorkflowResult) {
			r.ToolCalls = []WorkflowToolCall{{Name: "files.read", Outcome: "failed"}}
		}, want: "unsupported outcome"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := base
			tt.edit(&result)
			_, err := ScoreWorkflowResults([]WorkflowResult{result})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestScoreWorkflowResultsRejectsDuplicateStrategyID(t *testing.T) {
	result := WorkflowResult{SchemaVersion: WorkflowResultSchemaVersion, ID: "run", Strategy: "ranked"}
	_, err := ScoreWorkflowResults([]WorkflowResult{result, result})
	if err == nil || !strings.Contains(err.Error(), "duplicate workflow result") {
		t.Fatalf("error = %v", err)
	}
}
