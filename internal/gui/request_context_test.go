package gui

import (
	"fmt"
	"strings"
	"testing"

	"forge/internal/event"
)

func TestRequestContextReplay(t *testing.T) {
	a := queueApp(t)
	makeEvent := func(kind string, data map[string]any) event.Event {
		data["request_id"] = "same"
		data["prompt"] = "sensitive prompt"
		data["output"] = "sensitive output"
		return event.New(kind, "model/test", "run", a.SessionID(), data)
	}
	budget := makeEvent(event.ModelContextBudgeted, map[string]any{
		"strategy": "estimated", "after_tokens": 32, "budget": 128, "compacted": true,
		"context_summary": map[string]any{"messages": 2, "excluded": 4, "files": 1, "skill_bodies": 2, "repository": map[string]any{"symbols": 2, "lifecycle": 1, "trimmed": true, "path": "sensitive path"}},
	})
	start := makeEvent(event.ModelReqStarted, map[string]any{"turn": 1, "agent": "password=sensitive"})
	retry := makeEvent(event.ModelRetry, map[string]any{"error": "sensitive response"})
	done := makeEvent(event.ModelReqCompleted, map[string]any{"status": "ok", "usage_reported": true, "input_observed": true, "provider_usage": map[string]any{"input_tokens": 36}})
	foreign := budget
	foreign.SessionID = "other"
	child := start
	child.ConversationSessionID = a.SessionID()
	child.SessionID = "nested"
	items := a.hydrateActivityEvents([]event.Event{foreign, budget, start, retry, done, done, child})
	if len(items) != 2 || len(items[0].Events) != 4 {
		t.Fatal(items)
	}
	for _, want := range []string{"36 / 128 input tokens (provider)", "bodies 2", "symbol cards 2", "lifecycle records 1", "Excluded · session messages 4", "Truncated", "files 1"} {
		if !strings.Contains(items[0].Text, want) {
			t.Fatal(items[0].Text)
		}
	}
	if strings.Contains(fmt.Sprint(items)+normalizedDetailJSON(&items[0]), "sensitive") || !strings.Contains(items[1].Text, "unavailable") {
		t.Fatal(items)
	}
	a.recordActivityEvent(budget)
	if !strings.Contains(a.activities[0].Text, "Prepared · 32 / 128 input tokens (estimated)") {
		t.Fatal(a.activities)
	}
}
