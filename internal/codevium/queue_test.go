package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"forge/internal/model"
)

func TestReportedQueue(t *testing.T) {
	spans := map[string]any{"exclusive_s": map[string]any{"scheduler_queue_s": 0.002}}
	for _, tc := range []struct {
		name  string
		stats map[string]any
		want  string
	}{
		{"zero", map[string]any{"queue_wait_s": 0.0, "ttft_spans": spans}, "0"},
		{"scheduler", map[string]any{"ttft_spans": spans}, "2000"},
		{"receipt", map[string]any{"ttft_spans": map[string]any{"details": map[string]any{"scheduler": map[string]any{"queue_wait_s": 0.0000126}}}}, "13"},
		{"unrelated", map[string]any{"lock_wait_time_s": 2.0, "other": "private"}, "null"},
		{"invalid", map[string]any{"queue_wait_s": -1.0}, "null"},
		{"oversize", map[string]any{"queue_wait_s": 1e30}, "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := measure(t.Context(), true, &out, func(ctx context.Context) (proposal, error) {
				a := currentAttempt(ctx)
				for range 2 {
					a.usage(&model.Usage{ProviderStats: tc.stats})
				}
				return proposal{}, nil
			})
			var r struct{ Attempts []map[string]json.RawMessage }
			if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || len(r.Attempts) != 1 || strings.Contains(out.String(), "private") || string(r.Attempts[0]["queue_wait_us"]) != tc.want {
				t.Error("wrong or unsafe queue reading")
			}
		})
	}
}

func TestQueueWaitAcrossAttempts(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait []any
		want string
	}{
		{"zero", []any{0.0}, "0"},
		{"complete", []any{0.001, 0.0, 0.002}, "3000"},
		{"partial", []any{0.001, nil, 0.002}, "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := measure(t.Context(), true, &out, func(ctx context.Context) (proposal, error) {
				for i, s := range tc.wait {
					if i > 0 {
						nextAttempt(ctx, "repair")
					}
					a := currentAttempt(ctx)
					a.FirstTokenUS = new(int64(5000))
					a.usage(&model.Usage{ProviderStats: map[string]any{"queue_wait_s": s}})
				}
				return proposal{}, nil
			})
			var fields map[string]json.RawMessage
			if err != nil || json.Unmarshal(out.Bytes(), &fields) != nil || string(fields["queue_wait_total_us"]) != tc.want || string(fields["acceptance_us"]) != "null" || string(fields["first_token_total_us"]) != strconv.Itoa(5000*len(tc.wait)) {
				t.Fatal("incorrect queue, first token or acceptance timing")
			}
		})
	}
}
