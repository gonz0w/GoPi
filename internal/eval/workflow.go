package eval

import (
	"fmt"
	"sort"
	"strings"
)

const WorkflowResultSchemaVersion = 1

type ToolCallOutcome string

const (
	ToolCallValid   ToolCallOutcome = "valid"
	ToolCallInvalid ToolCallOutcome = "invalid"
)

// WorkflowToolCall records evaluator classification of one model-requested
// call. Invalid means malformed or rejected, not a valid call whose tool failed.
type WorkflowToolCall struct {
	Name       string          `json:"name"`
	Advertised bool            `json:"advertised"`
	Outcome    ToolCallOutcome `json:"outcome"`
}

// WorkflowResult is a portable observation from a real or replayed workflow.
// It deliberately contains no provider-specific fields so it can be scored in
// hermetic tests after collection by an external harness.
type WorkflowResult struct {
	SchemaVersion     int                `json:"schema_version"`
	ID                string             `json:"id"`
	Strategy          string             `json:"strategy"`
	Completed         bool               `json:"completed"`
	ToolCalls         []WorkflowToolCall `json:"tool_calls,omitempty"`
	RepairCount       int                `json:"repair_count"`
	Turns             int                `json:"turns"`
	InputTokens       int64              `json:"input_tokens"`
	CachedInputTokens int64              `json:"cached_input_tokens"`
	DurationMillis    int64              `json:"duration_ms"`
	TTFTMillis        *int64             `json:"ttft_ms,omitempty"`
	ContextOverflow   bool               `json:"context_overflow"`
}

type Ratio struct {
	Numerator   int64   `json:"numerator"`
	Denominator int64   `json:"denominator"`
	Value       float64 `json:"value"`
}

type Mean struct {
	Total   int64   `json:"total"`
	Samples int     `json:"samples"`
	Value   float64 `json:"value"`
}

type ReliabilityScore struct {
	Strategy              string `json:"strategy"`
	Runs                  int    `json:"runs"`
	WorkflowCompletion    Ratio  `json:"workflow_completion"`
	InvalidToolCalls      Ratio  `json:"invalid_tool_calls"`
	UnadvertisedToolCalls Ratio  `json:"unadvertised_tool_calls"`
	ContextOverflow       Ratio  `json:"context_overflow"`
	Turns                 Mean   `json:"turns"`
	ToolCalls             Mean   `json:"tool_calls"`
	Repairs               Mean   `json:"repairs"`
	InputTokens           Mean   `json:"input_tokens"`
	CachedInputTokens     Mean   `json:"cached_input_tokens"`
	CachedInputRatio      Ratio  `json:"cached_input_ratio"`
	DurationMillis        Mean   `json:"duration_ms"`
	TTFTMillis            Mean   `json:"ttft_ms"`
}

type ReliabilityReport struct {
	SchemaVersion int                `json:"schema_version"`
	Strategies    []ReliabilityScore `json:"strategies"`
}

// ScoreWorkflowResults validates observations, groups them by strategy, and
// computes order-independent reliability and efficiency metrics.
func ScoreWorkflowResults(results []WorkflowResult) (ReliabilityReport, error) {
	groups := map[string][]WorkflowResult{}
	seen := map[string]bool{}
	for _, result := range results {
		if err := validateWorkflowResult(result); err != nil {
			return ReliabilityReport{}, fmt.Errorf("workflow result %q: %w", result.ID, err)
		}
		key := strings.TrimSpace(result.Strategy) + "\x00" + strings.TrimSpace(result.ID)
		if seen[key] {
			return ReliabilityReport{}, fmt.Errorf("duplicate workflow result %q for strategy %q", result.ID, result.Strategy)
		}
		seen[key] = true
		result.ID = strings.TrimSpace(result.ID)
		result.Strategy = strings.TrimSpace(result.Strategy)
		groups[result.Strategy] = append(groups[result.Strategy], result)
	}

	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	report := ReliabilityReport{SchemaVersion: WorkflowResultSchemaVersion}
	for _, name := range names {
		report.Strategies = append(report.Strategies, scoreWorkflowStrategy(name, groups[name]))
	}
	return report, nil
}

func validateWorkflowResult(result WorkflowResult) error {
	if result.SchemaVersion != WorkflowResultSchemaVersion {
		return fmt.Errorf("unsupported schema version %d", result.SchemaVersion)
	}
	if strings.TrimSpace(result.ID) == "" {
		return fmt.Errorf("ID is empty")
	}
	if strings.TrimSpace(result.Strategy) == "" {
		return fmt.Errorf("strategy is empty")
	}
	if result.RepairCount < 0 || result.Turns < 0 || result.InputTokens < 0 || result.CachedInputTokens < 0 || result.DurationMillis < 0 {
		return fmt.Errorf("counts and durations must not be negative")
	}
	if result.CachedInputTokens > result.InputTokens {
		return fmt.Errorf("cached input tokens exceed input tokens")
	}
	if result.TTFTMillis != nil {
		if *result.TTFTMillis < 0 {
			return fmt.Errorf("TTFT must not be negative")
		}
		if *result.TTFTMillis > result.DurationMillis {
			return fmt.Errorf("TTFT exceeds duration")
		}
	}
	if result.Completed && result.ContextOverflow {
		return fmt.Errorf("completed result reports context overflow")
	}
	for _, call := range result.ToolCalls {
		if strings.TrimSpace(call.Name) == "" {
			return fmt.Errorf("tool call name is empty")
		}
		if call.Outcome != ToolCallValid && call.Outcome != ToolCallInvalid {
			return fmt.Errorf("tool call %q has unsupported outcome %q", call.Name, call.Outcome)
		}
	}
	return nil
}

func scoreWorkflowStrategy(name string, results []WorkflowResult) ReliabilityScore {
	score := ReliabilityScore{Strategy: name, Runs: len(results)}
	for _, result := range results {
		if result.Completed {
			score.WorkflowCompletion.Numerator++
		}
		if result.ContextOverflow {
			score.ContextOverflow.Numerator++
		}
		for _, call := range result.ToolCalls {
			if call.Outcome == ToolCallInvalid {
				score.InvalidToolCalls.Numerator++
			}
			if !call.Advertised {
				score.UnadvertisedToolCalls.Numerator++
			}
		}
		addMean(&score.Turns, int64(result.Turns))
		addMean(&score.ToolCalls, int64(len(result.ToolCalls)))
		addMean(&score.Repairs, int64(result.RepairCount))
		addMean(&score.InputTokens, result.InputTokens)
		addMean(&score.CachedInputTokens, result.CachedInputTokens)
		addMean(&score.DurationMillis, result.DurationMillis)
		if result.TTFTMillis != nil {
			addMean(&score.TTFTMillis, *result.TTFTMillis)
		}
		score.CachedInputRatio.Numerator += result.CachedInputTokens
		score.CachedInputRatio.Denominator += result.InputTokens
	}
	runs := int64(len(results))
	score.WorkflowCompletion.Denominator = runs
	score.ContextOverflow.Denominator = runs
	score.InvalidToolCalls.Denominator = score.ToolCalls.Total
	score.UnadvertisedToolCalls.Denominator = score.ToolCalls.Total
	finishRatio(&score.WorkflowCompletion)
	finishRatio(&score.ContextOverflow)
	finishRatio(&score.InvalidToolCalls)
	finishRatio(&score.UnadvertisedToolCalls)
	finishRatio(&score.CachedInputRatio)
	return score
}

func addMean(metric *Mean, value int64) {
	metric.Total += value
	metric.Samples++
	metric.Value = float64(metric.Total) / float64(metric.Samples)
}

func finishRatio(metric *Ratio) {
	if metric.Denominator == 0 {
		metric.Value = 0
		return
	}
	metric.Value = float64(metric.Numerator) / float64(metric.Denominator)
}
