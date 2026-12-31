package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"forge/internal/model"
)

func TestWorkerUsageDisplay(t *testing.T) {
	failure := errors.New("private failure")
	_, display, err := timedWorker(t.Context(), func(ctx context.Context) (proposal, error) {
		a := currentAttempt(ctx)
		a.usage(&model.Usage{
			InputTokens: 120, InputSource: model.TokenUsage,
			CachedInputTokens: 90, CachedSource: model.TokenUsage,
			ProviderStats: map[string]any{"peak_memory_bytes": 4294967296.0, "other": "private"},
		})
		a.usage(&model.Usage{CachedInputTokens: 7, CachedSource: model.TokenProviderStats})
		nextAttempt(ctx, "repair")
		currentAttempt(ctx).usage(&model.Usage{OutputSource: model.TokenUsage, CachedSource: model.TokenUsage})
		return proposal{}, failure
	})
	const want = `Attempt 1 (initial)
Input tokens  120
Cached input tokens  90
Output tokens  unknown
Peak memory (bytes)  4294967296

Attempt 2 (repair)
Input tokens  unknown
Cached input tokens  0
Output tokens  0
Peak memory (bytes)  unknown`
	if err != failure || strings.Contains(display, "private") || !strings.HasSuffix(display, want) {
		t.Fatal("incorrect or unsafe usage display")
	}
}

func TestWorkerPeakMemory(t *testing.T) {
	var out bytes.Buffer
	_, err := measure(t.Context(), true, &out, func(ctx context.Context) (proposal, error) {
		a := currentAttempt(ctx)
		for _, v := range []any{float64(0), float64(4294967296), float64(10), "private", -1.0, 4294967296.5, float64(1 << 53)} {
			a.usage(&model.Usage{ProviderStats: map[string]any{"peak_memory_bytes": v, "other": "private"}})
		}
		nextAttempt(ctx, "repair")
		currentAttempt(ctx).usage(&model.Usage{ProviderStats: map[string]any{"peak_memory_bytes": float64(0)}})
		nextAttempt(ctx, "repair")
		currentAttempt(ctx).usage(&model.Usage{ProviderStats: map[string]any{"peak_memory_bytes": "100"}})
		return proposal{}, nil
	})
	var r struct{ Attempts []map[string]json.RawMessage }
	if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || len(r.Attempts) != 3 || strings.Contains(out.String(), "private") {
		t.Fatal("invalid or unsafe report")
	}
	for i, want := range []string{"4294967296", "0", "null"} {
		if string(r.Attempts[i]["peak_memory_bytes"]) != want {
			t.Errorf("attempt %d missing peak or wrong value", i+1)
		}
	}
}
