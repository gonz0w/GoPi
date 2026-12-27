package execution

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"forge/internal/sandbox"
)

func TestHostRunsThroughLocalWithOptions(t *testing.T) {
	dir := t.TempDir()
	res, err := NewHost(dir).Run(context.Background(), Shell("pwd; printf 123456"), Options{
		MaxOutputBytes: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || res.Stdout != "3456" || !res.StdoutTruncated {
		t.Fatalf("result=%+v", res)
	}
	if strings.Contains(res.Stdout, dir) {
		t.Fatal("expected bounded output")
	}
}

func TestSandboxRunnerAppliesLimits(t *testing.T) {
	box := &sandbox.Fake{BoxName: "scoped"}
	runner := NewSandbox(box, SandboxLimits{
		Workspace:      "/workspace",
		DefaultTimeout: 3 * time.Second,
		MaxOutputBytes: 128,
		Network:        true,
		CPU:            2,
		MemoryMB:       512,
	})
	_, err := runner.Run(context.Background(), []string{"test", "./..."}, Options{
		Timeout: 10 * time.Second, MaxOutputBytes: 1024, Env: map[string]string{"A": "B"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(box.Last.Command, []string{"test", "./..."}) || box.Last.WorkDir != "/workspace" ||
		box.Last.Timeout != 3*time.Second || box.Last.MaxOutputBytes != 128 || !box.Last.Network ||
		box.Last.CPU != 2 || box.Last.MemoryMB != 512 || box.Last.Env["A"] != "B" {
		t.Fatalf("execution spec=%+v", box.Last)
	}
}

func TestSandboxRunnerStartAppliesLimits(t *testing.T) {
	box := &sandbox.Fake{BoxName: "scoped"}
	runner := NewSandbox(box, SandboxLimits{
		Workspace: "/workspace", DefaultTimeout: 3 * time.Second, MaxOutputBytes: 128,
		Network: true, CPU: 2, MemoryMB: 512,
	})
	_, err := runner.Start(context.Background(), []string{"mcp-server"}, Options{
		Timeout: 10 * time.Second, MaxOutputBytes: 1024, Env: map[string]string{"A": "B"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(box.Last.Command, []string{"mcp-server"}) || box.Last.WorkDir != "/workspace" ||
		box.Last.Timeout != 3*time.Second || box.Last.MaxOutputBytes != 128 || !box.Last.Network ||
		box.Last.CPU != 2 || box.Last.MemoryMB != 512 || box.Last.Env["A"] != "B" {
		t.Fatalf("execution spec=%+v", box.Last)
	}
}
