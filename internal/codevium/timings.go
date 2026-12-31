package codevium

import (
	"context"
	"fmt"
)

// SubmitWithTimings returns the same submission result with a redacted display
// for the native operator, including when the worker returns an error.
func (j Job) SubmitWithTimings(ctx context.Context) (proposal, string, error) {
	return timedWorker(ctx, j.Submit)
}

func timedWorker(ctx context.Context, run func(context.Context) (proposal, error)) (proposal, string, error) {
	p, m, err := collectMetrics(ctx, run)
	return p, formatTimings(m.ContextTotalUS, m.FirstTokenTotalUS, m.GenerationTotalUS, m.SandboxTotalUS, m.ClientTotalUS), err
}

// Only stage totals cross the presentation boundary.
func formatTimings(contextUS int64, firstTokenUS, generationUS, sandboxUS *int64, clientUS int64) string {
	helper := func(v *int64) string {
		if v == nil {
			return "unknown"
		}
		return fmt.Sprint(*v)
	}
	return fmt.Sprintf("Worker timings (microseconds)\nContext  %d\nFirst token  %s\nGeneration  %s\nSandbox  %s\nClient  %d", contextUS, helper(firstTokenUS), helper(generationUS), helper(sandboxUS), clientUS)
}
