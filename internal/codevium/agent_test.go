package codevium

import (
	"strings"
	"testing"
	"time"
)

func readyTask() Status {
	var s Status
	s.Project = strings.Repeat("a", 32)
	s.Baseline = strings.Repeat("b", 64)
	s.Task.ID = strings.Repeat("b", 32)
	s.Task.Objective = strings.Repeat("d", 32)
	s.Task.Base = s.Baseline
	s.Task.State = "ready"
	s.Task.Version = 1
	s.Task.Checkpoint.Role = "agent-a"
	s.Task.Checkpoint.Schema = "codevium.checkpoint/v1"
	g := &s.Task.Checkpoint.Grant
	g.Paths = []string{"pkg"}
	g.Budget = 4
	g.Deadline = time.Now().Unix() + 60
	g.Actions = []string{"claim", "publish-revision"}
	return s
}
func TestRejectStaleAndOutOfScope(t *testing.T) {
	s := readyTask()
	g := &s.Task.Checkpoint.Grant
	if !s.allowed("agent-a", "pkg/a.go") {
		t.Fatal("valid task refused")
	}
	for _, path := range []string{"pkg2/a.go", "pkg/../a.go", "/pkg/a.go", "pkg/a_test.go", "pkg/a.go,other"} {
		if s.allowed("agent-a", path) {
			t.Fatalf("accepted %q", path)
		}
	}
	if s.allowed("agent-b", "pkg/a.go") {
		t.Fatal("wrong identity")
	}
	s.Task.Version++
	if s.allowed("agent-a", "pkg/a.go") {
		t.Fatal("stale task")
	}
	s.Task.Version--
	g.Deadline = 1
	if s.allowed("agent-a", "pkg/a.go") {
		t.Fatal("expired")
	}
}

func TestBodyOnly(t *testing.T) {
	src := []byte("package p\nfunc Double(n int) int { return n }\nfunc Other(){}")
	for _, body := range []string{"return n", "return n }\nfunc Injected(){", "}{", "not valid!"} {
		if _, err := replaceBody(src, "Double", body); err == nil {
			t.Fatalf("accepted %q", body)
		}
	}
	got, err := replaceBody(src, "Double", "return n * 2")
	if err != nil || !strings.Contains(string(got), "return n * 2") || !strings.Contains(string(got), "func Other(){}") {
		t.Fatalf("%s %v", got, err)
	}
}

func TestWitnessIsLocationOnly(t *testing.T) {
	if got := witness("    quota_test.go:42: private text"); got != "quota_test.go:42" {
		t.Fatal(got)
	}
	for _, raw := range []string{"fatal: private error", "/etc/a.go:42: private", "../a.go:1: private", "test.go:0: error"} {
		if got := witness(raw); got != "" {
			t.Fatal(got)
		}
	}
}
