package codevium

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type phaseTimes struct {
	QueueWaitTotalUS *int64 `json:"queue_wait_total_us"`
	AcceptanceUS     *int64 `json:"acceptance_us"`
}

func phaseTimings(attempts []*attempt, verifiedSince time.Time) phaseTimes {
	if len(attempts) == 1 {
		return phaseTimes{QueueWaitTotalUS: attempts[0].QueueWaitUS}
	}
	return phaseTimes{}
}

func (p phaseTimes) display() string {
	return fmt.Sprintf("Queue wait  %s\nIndependent verification  %s", displayValue(p.QueueWaitTotalUS), displayValue(p.AcceptanceUS))
}

// VerifyWithTimings measures the signed acceptance check for this invocation.
// Failed checks provide no verified duration.
func (v Verification) VerifyWithTimings(ctx context.Context) (Acceptance, string, error) {
	started := time.Now()
	result, err := v.Verify(ctx)
	if err != nil {
		started = time.Time{}
	}
	return result, "Worker timings (microseconds)\n" + phaseTimings(nil, started).display(), err
}

// SubmitWithTimings returns the same submission result with a redacted display
// for the native operator, including when the worker returns an error.
func (j Job) SubmitWithTimings(ctx context.Context) (proposal, string, error) {
	return timedWorker(ctx, j.Submit)
}

func timedWorker(ctx context.Context, run func(context.Context) (proposal, error)) (proposal, string, error) {
	p, m, err := collectMetrics(ctx, run)
	var display strings.Builder
	display.WriteString(formatTimings(m.ContextTotalUS, m.FirstTokenTotalUS, m.GenerationTotalUS, m.SandboxTotalUS, m.ClientTotalUS))
	display.WriteString("\n" + m.phaseTimes.display())
	for i, a := range m.Attempts {
		kind := "initial"
		if a.Kind == "repair" {
			kind = "repair"
		}
		fmt.Fprintf(&display, "\n\nAttempt %d (%s)\n", i+1, kind)
		display.WriteString(formatUsage(tokenCount(a.Input), tokenCount(a.Cached), tokenCount(a.Output), a.PeakMemoryBytes))
	}
	return p, display.String(), err
}

func tokenCount(o *observation) *int64 {
	if o == nil {
		return nil
	}
	return new(int64(o.Tokens))
}

func displayValue(v *int64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprint(*v)
}

func formatTimings(contextUS int64, firstTokenUS, generationUS, sandboxUS *int64, clientUS int64) string {
	return fmt.Sprintf("Worker timings (microseconds)\nContext  %d\nFirst token  %s\nGeneration  %s\nSandbox  %s\nClient  %d", contextUS, displayValue(firstTokenUS), displayValue(generationUS), displayValue(sandboxUS), clientUS)
}

func formatUsage(input, cached, output, peakBytes *int64) string {
	return fmt.Sprintf("Input tokens  %s\nCached input tokens  %s\nOutput tokens  %s\nPeak memory (bytes)  %s", displayValue(input), displayValue(cached), displayValue(output), displayValue(peakBytes))
}
