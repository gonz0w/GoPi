package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"forge/internal/model"
)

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
