package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/provider/openai"
)

type measuredModel struct{ events []model.ModelEvent }

func (measuredModel) ID() string { return "private-model" }
func (m measuredModel) Stream(ctx context.Context, req model.Request) (<-chan model.ModelEvent, error) {
	ch := make(chan model.ModelEvent, len(m.events))
	for _, ev := range m.events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

func TestWorkerMetrics(t *testing.T) {
	for _, mode := range []string{"complete", "cancel", "incomplete", "omitted", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			deadline, _ := ctx.Deadline()
			var out bytes.Buffer
			p, err := measure(ctx, mode != "disabled", &out, func(inner context.Context) (proposal, error) {
				if got, _ := inner.Deadline(); !deadline.Equal(got) {
					t.Fatal("deadline changed")
				}
				events := []model.ModelEvent{{Type: model.TextDelta, Text: "private output"}}
				if mode != "omitted" {
					events = append(events, model.ModelEvent{Type: model.UsageEvent, Usage: &model.Usage{
						InputTokens: 8, InputSource: model.TokenUsage, CachedSource: model.TokenUsage,
						ProviderStats: map[string]any{"authorization": "private credential"},
					}})
				}
				if mode == "cancel" {
					cancel()
				}
				if mode != "incomplete" {
					events = append(events, model.ModelEvent{Type: model.CompletedEvent})
				}
				body, err := fill(inner, measuredModel{events}, "private intent", "private source")
				if err != nil {
					return proposal{}, err
				}
				if body != "private output" {
					t.Fatal("stream changed")
				}
				return proposal{Revision: "private revision"}, nil
			})
			failed := mode == "cancel" || mode == "incomplete"
			if (err != nil) != failed || !failed && p.Revision != "private revision" {
				t.Fatal("result changed")
			}
			if mode == "disabled" {
				if out.Len() != 0 {
					t.Fatal("unsolicited metrics")
				}
				return
			}
			var r report
			if json.Unmarshal(out.Bytes(), &r) != nil || len(r.Attempts) != 1 || r.AcceptanceUS != nil || strings.Contains(out.String(), "private") || strings.Contains(out.String(), "authorization") {
				t.Fatal("invalid report")
			}
			a := r.Attempts[0]
			if mode == "omitted" {
				if a.Cached != nil || a.Input != nil {
					t.Fatal("invented usage")
				}
			} else if a.Input == nil || a.Input.Tokens != 8 || a.Cached == nil || a.Cached.Tokens != 0 || a.Cached.Source != "usage" || a.Output != nil {
				t.Fatal("lost presence")
			}
			if a.FirstTokenUS == nil || a.GenerationUS == nil || a.SandboxUS != nil || a.TotalUS > r.ProposalUS {
				t.Fatal("invalid timing")
			}
			if mode == "incomplete" && a.Stream != "incomplete" || mode == "cancel" && a.Stream != "interrupted" || !failed && a.Stream != "complete" {
				t.Fatal("wrong stream state")
			}
			if mode == "incomplete" && r.Outcome != "stopped_before_claim" || mode == "cancel" && r.Outcome != "interrupted" {
				t.Fatal("wrong stream outcome")
			}
		})
	}
}

func TestWorkerStageTotals(t *testing.T) {
	for _, tc := range []struct {
		name                string
		stages              [][2]int64
		contextUS, clientUS int64
	}{
		{"zero", [][2]int64{{0, 0}}, 0, 0},
		{"single", [][2]int64{{3, 17}}, 3, 17},
		{"interrupted repair", [][2]int64{{7, 11}, {13, 0}, {0, 23}}, 20, 34},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out bytes.Buffer
			_, err := measure(ctx, true, &out, func(inner context.Context) (proposal, error) {
				for i, stage := range tc.stages {
					if i == 1 {
						nextAttempt(inner, "initial")
					}
					if i == 2 {
						nextAttempt(inner, "repair")
					}
					a := currentAttempt(inner)
					a.ContextUS, a.ClientUS = stage[0], stage[1]
					sandboxUS := int64(99)
					a.SandboxUS = &sandboxUS
				}
				if tc.name == "interrupted repair" {
					cancel()
				}
				return proposal{}, inner.Err()
			})
			var r struct {
				report
				Context *int64 `json:"context_total_us"`
				Client  *int64 `json:"client_total_us"`
			}
			if err != ctx.Err() || json.Unmarshal(out.Bytes(), &r) != nil || len(r.Attempts) != len(tc.stages) || r.AcceptanceUS != nil {
				t.Fatal("changed worker result or report")
			}
			if r.Context == nil || *r.Context != tc.contextUS || r.Client == nil || *r.Client != tc.clientUS {
				t.Fatal("missing or incorrect stage totals")
			}
			for i, a := range r.Attempts {
				if a.ContextUS != tc.stages[i][0] || a.ClientUS != tc.stages[i][1] || a.FirstTokenUS != nil || a.GenerationUS != nil || a.SandboxUS == nil || *a.SandboxUS != 99 {
					t.Fatal("changed attempt evidence")
				}
			}
		})
	}
}

func TestNullableStageTotals(t *testing.T) {
	type stages struct{ first, generation, sandbox *int64 }
	known := func(first, generation, sandbox int64) stages {
		return stages{&first, &generation, &sandbox}
	}
	for _, tc := range []struct {
		name string
		rows []stages
		want [3]string
	}{
		{"unknown", []stages{{}}, [3]string{"null", "null", "null"}},
		{"measured zero", []stages{known(0, 0, 0)}, [3]string{"0", "0", "0"}},
		{"sum", []stages{known(2, 3, 5), known(7, 11, 13)}, [3]string{"9", "14", "18"}},
		{"first missing", []stages{{nil, new(int64(3)), new(int64(5))}, known(7, 11, 13)}, [3]string{"null", "14", "18"}},
		{"middle missing", []stages{known(1, 2, 3), {new(int64(0)), nil, new(int64(4))}, known(5, 6, 7)}, [3]string{"6", "null", "14"}},
		{"last missing", []stages{known(1, 2, 3), {new(int64(0)), new(int64(4)), nil}}, [3]string{"1", "6", "null"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := measure(t.Context(), true, &out, func(ctx context.Context) (proposal, error) {
				for i, row := range tc.rows {
					if i > 0 {
						nextAttempt(ctx, "repair")
					}
					a := currentAttempt(ctx)
					a.FirstTokenUS, a.GenerationUS, a.SandboxUS = row.first, row.generation, row.sandbox
				}
				return proposal{}, nil
			})
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(out.Bytes(), &fields) != nil {
				t.Fatal("invalid report")
			}
			for i, key := range []string{"first_token_total_us", "generation_total_us", "sandbox_total_us"} {
				if got := string(fields[key]); got != tc.want[i] {
					t.Errorf("%s = %q, want %s", key, got, tc.want[i])
				}
			}
		})
	}
}

func TestIncompleteStreamEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, want string
	}{
		{"repair", "stopped_before_claim"},
		{"earlier", "unconfirmed"},
		{"passed checks", "unconfirmed"},
		{"empty checks", "unconfirmed"},
		{"cancelled", "interrupted"},
		{"success", "proposal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out bytes.Buffer
			failure := errors.New("private error")
			_, err := measure(ctx, true, &out, func(inner context.Context) (proposal, error) {
				if tc.name == "repair" {
					currentAttempt(inner).Checks = &goChecks{Required: "failed"}
					nextAttempt(inner, "repair")
				}
				a := currentAttempt(inner)
				a.Stream = "incomplete"
				switch tc.name {
				case "earlier":
					nextAttempt(inner, "repair")
				case "passed checks":
					a.Checks = &goChecks{Required: "passed"}
				case "empty checks":
					a.Checks = &goChecks{}
				case "cancelled":
					cancel()
				case "success":
					return proposal{}, nil
				}
				return proposal{}, failure
			})
			var r report
			if tc.name == "success" && err != nil || tc.name != "success" && err != failure {
				t.Fatal("changed invocation result")
			}
			if json.Unmarshal(out.Bytes(), &r) != nil || r.Outcome != tc.want || strings.Contains(out.String(), "private") {
				t.Fatal("incorrect or unsafe outcome")
			}
		})
	}
}

func TestMeasureOutcomePrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, want              string
		success, cancel, repair bool
	}{
		{"incomplete before claim", "stopped_before_claim", false, false, false},
		{"cancelled", "interrupted", false, true, false},
		{"success", "proposal", true, false, false},
		{"cancel after success", "proposal", true, true, false},
		{"repair without evidence", "unconfirmed", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out bytes.Buffer
			var wantErr error
			if !tc.success {
				wantErr = errors.New("private failure")
			}
			want := proposal{Revision: "private revision"}
			got, err := measure(ctx, true, &out, func(inner context.Context) (proposal, error) {
				currentAttempt(inner).Checks = &goChecks{Required: "incomplete"}
				if tc.repair {
					nextAttempt(inner, "repair")
				}
				if tc.cancel {
					cancel()
				}
				return want, wantErr
			})
			if got != want || err != wantErr || strings.Contains(out.String(), "private") {
				t.Fatal("changed result or disclosed private data")
			}
			var r report
			if json.Unmarshal(out.Bytes(), &r) != nil || r.Outcome != tc.want {
				t.Fatalf("got %q, want %q", r.Outcome, tc.want)
			}
		})
	}
}

func TestRejectionMetrics(t *testing.T) {
	for _, tc := range []struct{ reason, want string }{
		{"format", "format"}, {"syntax", "syntax"}, {"private diagnostic", ""},
	} {
		var out bytes.Buffer
		rejection := rejectedBody{tc.reason}
		_, err := measure(t.Context(), true, &out, func(ctx context.Context) (proposal, error) {
			nextAttempt(ctx, "repair")
			return proposal{}, rejection
		})
		var r report
		if err != rejection || err.Error() != badEdit.Error() || json.Unmarshal(out.Bytes(), &r) != nil ||
			len(r.Attempts) != 2 || r.Attempts[0].BodyRejection != "" ||
			r.Attempts[1].BodyRejection != tc.want || strings.Contains(out.String(), "private") {
			t.Fatal("wrong rejection attribution or disclosure")
		}
	}
}

func TestEmptyInterruptedMetrics(t *testing.T) {
	ctx, r := startReport(t.Context())
	_, err := fill(ctx, measuredModel{}, "private", "private")
	if !errors.Is(err, badEdit) || r.Attempts[0].FirstTokenUS != nil || r.Attempts[0].GenerationUS != nil {
		t.Fatal("invented tokens")
	}
}

// This synthetic experiment never claims a task or publishes a proposal.
func TestWorkerReuse(t *testing.T) {
	name := os.Getenv("FORGE_REPLAY_MODEL")
	if name == "" {
		t.Skip("requires explicit loopback model")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_REPLAY_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid replay port")
	}
	mdl := openai.NewLoopback(name, uint16(port))
	parent, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	for i, goal := range []string{"Return twice n", "Return twice n", "Return three times n"} {
		ctx, r := startReport(parent)
		src := []byte("package p\nfunc Solve(n int) int {\n" + strings.Repeat("// Synthetic replay input with stable context.\n", 80) + "return n\n}")
		fragment, err := timedContext(ctx, src, "Solve", "solve.go")
		if err != nil {
			t.Fatal(err)
		}
		_, err = fill(ctx, mdl, goal, fragment)
		r.finish(ctx, err)
		if err != nil {
			t.Fatal("replay incomplete")
		}
		b, _ := json.Marshal(r.Attempts[0])
		t.Logf("case %d %s", i, b)
	}
}

func TestMetricsCLISeparation(t *testing.T) {
	for _, action := range []string{"propose", "submit"} {
		var out, diag bytes.Buffer
		args := []string{action, "--client", "/private/client", "--agent", "agent-a", "--work", "/private/work", "--metrics", "--intent", "private intent", "--port", "8000", "--model", "private-model"}
		if action == "submit" {
			args = append(args, "--targets", "private.go:Func")
		} else {
			args = append(args, "--state", "/private/state", "--function", "Func")
		}
		err := run(t.Context(), args, &out, &diag)
		var r report
		if err == nil || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &r) != nil || r.Outcome != "unconfirmed" || len(r.Attempts) != 1 || r.Attempts[0].Stream != "not_started" || strings.Contains(diag.String(), "private") {
			t.Fatal("diagnostics boundary")
		}
	}
}

func TestInterruptedClientMetrics(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"metrics", "timings"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			run := func(ctx context.Context) (proposal, error) {
				m := measuredModel{[]model.ModelEvent{
					{Type: model.TextDelta, Text: "private output"},
					{Type: model.CompletedEvent},
				}}
				if _, err := fill(ctx, m, "private prompt", "private source"); err != nil {
					return proposal{}, err
				}
				// Wait for the client to emit its receipt before cancelling.
				done := make(chan struct{})
				go func() {
					defer close(done)
					tick := time.NewTicker(time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-tick.C:
							if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
								cancel()
								return
							}
						}
					}
				}()
				err := executeClient(ctx, binary, dir, "propose", &proposal{}, []string{"local", "propose", "--private-interrupt"})
				if ctx.Err() == nil {
					cancel()
					<-done
					t.Fatal("client exited before cancellation")
				}
				<-done
				return proposal{}, err
			}
			var out bytes.Buffer
			var err error
			if mode == "metrics" {
				_, err = measure(ctx, true, &out, run)
			} else {
				var display string
				_, display, err = timedWorker(ctx, run)
				out.WriteString(display)
			}
			const receipt = "0123456789abcdef0123456789abcdef"
			if ctx.Err() != context.Canceled || !errors.Is(err, unresolved) || !strings.Contains(err.Error(), receipt) {
				t.Fatal("lost the interrupted publication or its recovery receipt")
			}
			for _, secret := range []string{dir, binary, "private", receipt} {
				if strings.Contains(out.String(), secret) {
					t.Fatal("diagnostics exposed private data")
				}
			}
			if mode == "timings" {
				if !strings.Contains(out.String(), "\nClient  ") || !strings.Contains(out.String(), "Independent verification  unknown") {
					t.Fatal("missing client timing or invented verification")
				}
				return
			}
			r := workerReport{report: &report{}}
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if len(r.Attempts) != 1 {
				t.Fatal("invalid interrupted report")
			}
			a := r.Attempts[0]
			if r.Outcome != "interrupted" || a.Stream != "complete" || r.AcceptanceUS != nil {
				t.Fatal("model completion must not confirm publication or acceptance")
			}
			if a.ClientUS <= 0 || r.ClientTotalUS != a.ClientUS || a.ClientUS > a.TotalUS || a.TotalUS > r.ProposalUS {
				t.Fatal("incorrect interrupted client duration")
			}
		})
	}
}

func BenchmarkWorkerDiagnostics(b *testing.B) {
	m := measuredModel{[]model.ModelEvent{
		{Type: model.TextDelta, Text: "return n + 1"},
		{Type: model.UsageEvent, Usage: &model.Usage{
			InputTokens: 32, InputSource: model.TokenUsage, CachedInputTokens: 8, CachedSource: model.TokenUsage,
			OutputTokens: 4, OutputSource: model.TokenUsage,
			ProviderStats: map[string]any{"queue_wait_s": 0.001, "peak_memory_bytes": 1024.0},
		}},
		{Type: model.CompletedEvent},
	}}
	run := func(ctx context.Context) (proposal, error) {
		_, err := fill(ctx, m, "increment n", "return n")
		return proposal{}, err
	}
	for _, mode := range []string{"disabled", "collect", "json", "timings"} {
		b.Run(mode, func(b *testing.B) {
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				var err error
				switch mode {
				case "disabled":
					_, err = measure(ctx, false, io.Discard, run)
				case "collect":
					_, _, err = collectMetrics(ctx, run)
				case "json":
					_, err = measure(ctx, true, io.Discard, run)
				case "timings":
					_, _, err = timedWorker(ctx, run)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
