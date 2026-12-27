package graph

import "testing"

func TestStateGetSetMerge(t *testing.T) {
	s := State{}
	s.Set("task", "auth")
	s.Set("nested.flag", true)
	if s.Get("task") != "auth" {
		t.Fatal(s.Get("task"))
	}
	if !AsBool(s.Get("nested.flag")) {
		t.Fatal("nested")
	}
	s.Merge(State{"review_attempts": 1.0, "nested": map[string]any{"other": "x"}})
	if s.Get("review_attempts") != 1.0 {
		t.Fatal(s.Get("review_attempts"))
	}
	if s.Get("nested.flag") != true || s.Get("nested.other") != "x" {
		t.Fatalf("%v", s.Get("nested"))
	}
	snap := s.Snapshot()
	snap.Set("task", "other")
	if s.Get("task") != "auth" {
		t.Fatal("snapshot mutated original")
	}
}
