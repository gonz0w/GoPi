package shell

import (
	"context"
	"errors"
	"testing"

	"forge/internal/ferr"
	"forge/internal/tool"
)

type rt struct {
	deny error
	last []string
}

func (rt) Workspace() string { return "." }
func (r *rt) Run(_ context.Context, command []string, _ tool.ExecOpts) (tool.ExecResult, error) {
	r.last = command
	return tool.ExecResult{Stdout: "ok"}, nil
}
func (rt) AllowPath(string, string) error                 { return nil }
func (r *rt) AllowCommand(string) error                   { return r.deny }
func (rt) AllowNetwork(string) error                      { return nil }
func (r *rt) Hook(context.Context, string, string) string { return "" }

func TestExecPolicyAndRun(t *testing.T) {
	r := &rt{}
	out, err := (Exec{}).Execute(context.Background(), []byte(`{"command":"echo hi"}`), r)
	if err != nil || out.Content != "ok" {
		t.Fatalf("%v %q", err, out.Content)
	}
	if len(r.last) < 3 {
		t.Fatalf("argv %+v", r.last)
	}
	r.deny = ferr.Policy("command", "denied")
	out, err = (Exec{}).Execute(context.Background(), []byte(`{"command":"sudo ls"}`), r)
	if err == nil || !out.IsError {
		t.Fatalf("expected deny %v %+v", err, out)
	}
	if !errors.Is(err, r.deny) && !ferr.IsKind(err, ferr.KindPolicy) {
		t.Fatalf("kind %v", err)
	}
}
