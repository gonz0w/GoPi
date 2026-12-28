package gui

import (
	"strings"
	"testing"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/session"
)

func TestInferenceEvents(t *testing.T) {
	a := queueApp(t)
	rev := a.modelRevision()
	emit := func(kind, id string, data map[string]any) {
		data["model_revision"] = rev
		data["request_id"] = id
		a.apply(event.New(kind, "model/test", "run", a.SessionID(), data))
	}
	emit(event.ModelContextBudgeted, "a", map[string]any{"strategy": "estimated", "after_tokens": 25, "budget": 100})
	emit(event.ModelReqStarted, "a", map[string]any{"provider": "local", "provider_model": "fixture"})
	if !strings.Contains(a.inferenceCaption(), "~25%") {
		t.Fatal(a.inferenceCaption())
	}
	usage := map[string]any{"input_tokens": 30, "output_tokens": 40, "provider_stats": map[string]any{"peak_memory_bytes": 1048576, "other": "sensitive"}}
	complete := map[string]any{"status": "ok", "duration_ms": 2000, "first_delta_us": 21000, "usage_reported": true, "input_observed": true, "output_observed": true, "provider_usage": usage}
	emit(event.ModelReqCompleted, "a", complete)
	r := a.reading()
	if r.tokens != 30 || r.rate != "20.0 tokens/s" || r.first != "21.0 ms" || r.memory != "1.0 MiB" {
		t.Fatal(r)
	}
	a.apply(event.New(event.ModelReqStarted, "model/test", "run", "elsewhere", map[string]any{"request_id": "foreign", "model_revision": rev}))
	if a.reading() != r {
		t.Fatal("foreign request")
	}
	emit(event.ModelReqStarted, "b", map[string]any{})
	emit(event.ModelReqCompleted, "a", complete)
	emit(event.ModelReqCompleted, "b", map[string]any{"status": "ok", "duration_ms": 12, "usage_reported": true, "provider_usage": map[string]any{"output_tokens": 0}})
	r = a.reading()
	if r.id != "b" || r.rate != "" || r.first != "" || r.memory != "" || r.strategy != "" {
		t.Fatal(r)
	}
	for _, profile := range []string{"model", "different"} {
		a.rt.Models.Register(profile, &model.Fake{})
		if a.reading().id != "" {
			t.Fatal("stale after model change")
		}
		emit(event.ModelReqStarted, "old", map[string]any{})
		if a.reading().id != "" {
			t.Fatal("old revision")
		}
		rev = a.modelRevision()
		emit(event.ModelReqStarted, "new", map[string]any{})
	}
	a.sess = session.New("worker", "model")
	a.hydrate()
	if a.reading().id != "" {
		t.Fatal("stale session")
	}
}
