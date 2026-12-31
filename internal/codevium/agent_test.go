package codevium

import (
	"bytes"
	"errors"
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

func TestSingleGoFence(t *testing.T) {
	src := []byte("package p\nfunc F(n int) int { return n }\nfunc G(){}")
	const body = "if n < 0 { return 0 }\nreturn n + 1"
	const fenced = "```go\n" + body + "\n```"
	want, err := replaceBody(src, "F", body)
	if err != nil {
		t.Fatal(err)
	}
	for _, reply := range []string{fenced, "\n " + fenced + "\n", strings.ReplaceAll(fenced, "\n", "\r\n")} {
		got, err := replaceBody(src, "F", reply)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("fenced and plain edits differ", err)
		}
	}
	for _, reply := range []string{
		"private\n" + fenced, fenced + "\nprivate", fenced + "\n" + fenced,
		"```\nreturn 2\n```", "```Go\nreturn 2\n```", "```go extra\nreturn 2\n```",
		"```go\nreturn 2", "```go\nreturn 2```", "```go\nreturn 2\n````",
		"```go\n" + fenced + "\n```", "```go\nreturn 2\n// ```\n```",
		"```go\n\n```", "```go\n// private\n```", "```go\nreturn n\n```",
		"```go\nreturn +\n```", "```go\n{return 2}\n```", "```go\nfunc F(){}\n```",
		"```go\nreturn 2 }\nfunc private(){\n```",
	} {
		got, err := replaceBody(src, "F", reply)
		if got != nil || !errors.Is(err, badEdit) || err.Error() != badEdit.Error() {
			t.Fatal("expected opaque rejection")
		}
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

func TestFunctionContext(t *testing.T) {
	src := []byte(`package demo
func Entry(n int) int { return first(n) + first(n) }
func first(n int) int { return second(n) }
func second(n int) int { return third(n) }
func third(n int) int { return 3 }
func unrelated() int { return 42 }
func shadow(first func(int) int) int { return first(1) }
`)
	got, err := functionContext(src, "Entry", "logic.go")
	if err != nil || strings.Count(got, "func first") != 1 || !strings.Contains(got, "logic.go:4") || !strings.Contains(got, "func second") || strings.Contains(got, "func third") || strings.Contains(got, "unrelated") {
		t.Fatalf("bounded context: %q %v", got, err)
	}
	shadow, err := functionContext(src, "shadow", "logic.go")
	if err != nil || strings.Contains(shadow, "func first") {
		t.Fatal("followed a shadowed function")
	}
	large := []byte("package p\nfunc Target(){ helper() }\nfunc helper(){ /*" + strings.Repeat("z", 20000) + "*/ }")
	got, err = functionContext(large, "Target", "large.go")
	if err != nil || got != "func Target(){ helper() }" {
		t.Fatal("oversized helper entered the prompt")
	}
}
