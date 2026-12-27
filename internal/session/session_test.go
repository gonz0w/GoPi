package session

import (
	"testing"

	"forge/internal/model"
)

func TestPushHistoryCapsAndDedups(t *testing.T) {
	var h []string
	h = PushHistory(h, "  one  ")
	h = PushHistory(h, "one")
	h = PushHistory(h, "")
	if len(h) != 1 || h[0] != "one" {
		t.Fatalf("dedup: %#v", h)
	}
	for i := 0; i < MaxHistory+5; i++ {
		h = PushHistory(h, string(rune('a'+i%26))+string(rune('0'+i%10)))
	}
	if len(h) != MaxHistory {
		t.Fatalf("len=%d want %d", len(h), MaxHistory)
	}
}

func TestInputHistoryFallback(t *testing.T) {
	s := New("default", "m")
	s.Add(model.Message{Role: "system", Content: "sys"})
	s.Add(model.Message{Role: "user", Content: "hello"})
	s.Add(model.Message{Role: "assistant", Content: "hi"})
	s.Add(model.Message{Role: "user", Content: "again"})
	got := s.InputHistory()
	if len(got) != 2 || got[0] != "hello" || got[1] != "again" {
		t.Fatalf("fallback: %#v", got)
	}
	s.History = []string{"/help", "typed"}
	got = s.InputHistory()
	if len(got) != 2 || got[0] != "/help" || got[1] != "typed" {
		t.Fatalf("stored: %#v", got)
	}
}

func TestHasConversation(t *testing.T) {
	s := New("default", "m")
	if s.HasConversation() {
		t.Fatal("empty")
	}
	s.Add(model.Message{Role: "system", Content: "sys"})
	if s.HasConversation() {
		t.Fatal("system only")
	}
	s.Add(model.Message{Role: "user", Content: "hi"})
	if !s.HasConversation() {
		t.Fatal("user")
	}
}
