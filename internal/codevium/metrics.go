package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"time"

	"forge/internal/model"
)

// A report belongs to one serial worker invocation. Never copy provider maps,
// command arguments, identifiers, diagnostics or model text into it.
type report struct {
	SchemaVersion int        `json:"schema_version"`
	Attempts      []*attempt `json:"attempts"`
	ProposalUS    int64      `json:"proposal_us"`
	phaseTimes
	Outcome string `json:"outcome"`
	start   time.Time
}
type attempt struct {
	BodyRejection   string       `json:"body_rejection,omitempty"`
	Checks          *goChecks    `json:"checks,omitempty"`
	Kind            string       `json:"kind"`
	ContextUS       int64        `json:"context_us"`
	QueueWaitUS     *int64       `json:"queue_wait_us"`
	FirstTokenUS    *int64       `json:"first_token_us"`
	GenerationUS    *int64       `json:"generation_us"`
	SandboxUS       *int64       `json:"sandbox_us"`
	ClientUS        int64        `json:"client_us"`
	TotalUS         int64        `json:"total_us"`
	Stream          string       `json:"stream"`
	Input           *observation `json:"input_tokens"`
	Cached          *observation `json:"cached_input_tokens"`
	Output          *observation `json:"output_tokens"`
	PeakMemoryBytes *int64       `json:"peak_memory_bytes"`
	start           time.Time
}
type observation struct {
	Tokens int    `json:"tokens"`
	Source string `json:"source"`
}
type reportKey struct{}

func startReport(ctx context.Context) (context.Context, *report) {
	r := &report{SchemaVersion: 1, start: time.Now()}
	ctx = context.WithValue(ctx, reportKey{}, r)
	nextAttempt(ctx, "initial")
	return ctx, r
}
func nextAttempt(ctx context.Context, kind string) {
	r, _ := ctx.Value(reportKey{}).(*report)
	if r == nil {
		return
	}
	now := time.Now()
	if a := currentAttempt(ctx); a != nil {
		a.TotalUS = now.Sub(a.start).Microseconds()
	}
	r.Attempts = append(r.Attempts, &attempt{Kind: kind, Stream: "not_started", start: now})
}
func currentAttempt(ctx context.Context) *attempt {
	r, _ := ctx.Value(reportKey{}).(*report)
	if r == nil || len(r.Attempts) == 0 {
		return nil
	}
	return r.Attempts[len(r.Attempts)-1]
}
func (r *report) finish(ctx context.Context, err error) {
	a := r.Attempts[len(r.Attempts)-1]
	now := time.Now()
	a.TotalUS = now.Sub(a.start).Microseconds()
	r.ProposalUS = now.Sub(r.start).Microseconds()
	r.Outcome = "proposal"
	if err != nil {
		r.Outcome = "unconfirmed"
		var rejection rejectedBody
		if errors.As(err, &rejection) {
			switch rejection.reason {
			case "empty", "too_large", "markdown", "function_wrapper", "outer_block", "syntax", "extra_declaration", "format", "unchanged":
				a.BodyRejection = rejection.reason
			}
		}
	}
	if ctx.Err() != nil && err != nil {
		r.Outcome = "interrupted"
	}
}

type workerReport struct {
	*report
	ContextTotalUS    int64  `json:"context_total_us"`
	ClientTotalUS     int64  `json:"client_total_us"`
	FirstTokenTotalUS *int64 `json:"first_token_total_us"`
	GenerationTotalUS *int64 `json:"generation_total_us"`
	SandboxTotalUS    *int64 `json:"sandbox_total_us"`
}

// Metrics are best effort. A failed diagnostic write cannot change publication.
func measure(ctx context.Context, enabled bool, out io.Writer, run func(context.Context) (proposal, error)) (proposal, error) {
	if !enabled {
		return run(ctx)
	}
	p, totals, err := collectMetrics(ctx, run)
	_ = json.NewEncoder(out).Encode(totals)
	return p, err
}

func collectMetrics(ctx context.Context, run func(context.Context) (proposal, error)) (proposal, workerReport, error) {
	ctx, r := startReport(ctx)
	p, err := run(ctx)
	r.finish(ctx, err)
	r.phaseTimes = phaseTimings(r.Attempts, time.Time{})
	if r.Outcome == "unconfirmed" {
		a := currentAttempt(ctx)
		if a != nil && a.Stream == "incomplete" && a.Checks == nil {
			r.Outcome = "stopped_before_claim"
		}
		if a != nil && a.Checks != nil && a.Checks.Required == "incomplete" {
			r.Outcome = "stopped_before_claim"
		}
	}
	var contextTotalUS, clientTotalUS int64
	firstTokenTotalUS := new(int64)
	generationTotalUS := new(int64)
	sandboxTotalUS := new(int64)
	for _, a := range r.Attempts {
		contextTotalUS += a.ContextUS
		clientTotalUS += a.ClientUS
		if a.FirstTokenUS == nil {
			firstTokenTotalUS = nil
		} else if firstTokenTotalUS != nil {
			*firstTokenTotalUS += *a.FirstTokenUS
		}
		if a.GenerationUS == nil {
			generationTotalUS = nil
		} else if generationTotalUS != nil {
			*generationTotalUS += *a.GenerationUS
		}
		if a.SandboxUS == nil {
			sandboxTotalUS = nil
		} else if sandboxTotalUS != nil {
			*sandboxTotalUS += *a.SandboxUS
		}
	}
	return p, workerReport{r, contextTotalUS, clientTotalUS, firstTokenTotalUS, generationTotalUS, sandboxTotalUS}, err
}

func observe(dst **observation, value int, source model.TokenSource) {
	if value < 0 {
		return
	}
	switch source {
	case model.TokenUsage:
		*dst = &observation{value, "usage"}
	case model.TokenProviderStats:
		if *dst == nil || (*dst).Source != "usage" {
			*dst = &observation{value, "provider_stats"}
		}
	}
}

func (a *attempt) usage(u *model.Usage) {
	if u == nil {
		return
	}
	observe(&a.Input, u.InputTokens, u.InputSource)
	observe(&a.Cached, u.CachedInputTokens, u.CachedSource)
	observe(&a.Output, u.OutputTokens, u.OutputSource)
	if wait := reportedQueue(u.ProviderStats); wait != nil {
		a.QueueWaitUS = wait
	}
	// Extension numbers arrive as JSON float64 values. Only retain an
	// exact, nonnegative byte count, never the provider map.
	if n, ok := u.ProviderStats["peak_memory_bytes"].(float64); ok && n >= 0 && n < 1<<53 && float64(int64(n)) == n {
		if a.PeakMemoryBytes == nil || int64(n) > *a.PeakMemoryBytes {
			a.PeakMemoryBytes = new(int64(n))
		}
	}
}

// Queue evidence can appear in several places in the same request.
// Lock wait includes other work and cannot establish time in the queue.
func reportedQueue(stats map[string]any) *int64 {
	spans, _ := stats["ttft_spans"].(map[string]any)
	details, _ := spans["details"].(map[string]any)
	scheduler, _ := details["scheduler"].(map[string]any)
	exclusive, _ := spans["exclusive_s"].(map[string]any)
	for _, v := range []any{stats["queue_wait_s"], scheduler["queue_wait_s"], exclusive["scheduler_queue_s"]} {
		// Worker invocations have a five-minute deadline.
		if s, ok := v.(float64); ok && s >= 0 && s <= 300 {
			return new(int64(math.Round(s * 1e6)))
		}
	}
	return nil
}

func timedContext(ctx context.Context, src []byte, name, file string) (string, error) {
	if a := currentAttempt(ctx); a != nil {
		start := time.Now()
		defer func() { a.ContextUS += time.Since(start).Microseconds() }()
	}
	return functionContext(src, name, file)
}
