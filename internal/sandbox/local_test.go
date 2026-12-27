package sandbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"forge/internal/config"
)

func TestLocalExecAndTimeout(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	res, err := s.Execute(context.Background(), ExecutionSpec{Command: []string{"echo", "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Stdout, "hi") {
		t.Fatalf("stdout %q", res.Stdout)
	}
	if res.StdoutTruncated || res.StderrTruncated {
		t.Fatal("short output reported as truncated")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = s.Execute(ctx, ExecutionSpec{Command: []string{"sleep", "2"}})
	if err == nil {
		t.Fatal("expected timeout")
	}
}

func TestLocalReturnsLaunchErrors(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	res, err := s.Execute(context.Background(), ExecutionSpec{Command: []string{"forge-command-that-does-not-exist"}})
	if err == nil || res.ExitCode != 1 {
		t.Fatalf("result=%+v error=%v", res, err)
	}
}

func TestLocalBoundsHighVolumeOutput(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	const limit = 128
	res, err := s.Execute(context.Background(), ExecutionSpec{
		Command:        helperCommand(),
		Env:            map[string]string{"GO_WANT_SANDBOX_HELPER": "volume"},
		MaxOutputBytes: limit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("exit code = %d, want 7", res.ExitCode)
	}
	if len(res.Stdout) != limit || !strings.HasSuffix(res.Stdout, "stdout-tail") {
		t.Fatalf("stdout length = %d, tail = %q", len(res.Stdout), res.Stdout)
	}
	if len(res.Stderr) != limit || !strings.HasSuffix(res.Stderr, "stderr-tail") {
		t.Fatalf("stderr length = %d, tail = %q", len(res.Stderr), res.Stderr)
	}
	if !res.StdoutTruncated || !res.StderrTruncated {
		t.Fatalf("truncation flags = stdout:%t stderr:%t", res.StdoutTruncated, res.StderrTruncated)
	}
}

func TestLocalCancellationWithHighVolumeOutput(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	const limit = 256
	res, err := s.Execute(ctx, ExecutionSpec{
		Command:        helperCommand(),
		Env:            map[string]string{"GO_WANT_SANDBOX_HELPER": "continuous"},
		MaxOutputBytes: limit,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
	if len(res.Stdout) > limit || len(res.Stderr) > limit {
		t.Fatalf("output lengths = stdout:%d stderr:%d", len(res.Stdout), len(res.Stderr))
	}
	if !res.StdoutTruncated || !res.StderrTruncated {
		t.Fatalf("truncation flags = stdout:%t stderr:%t", res.StdoutTruncated, res.StderrTruncated)
	}
}

func TestLocalStartBidirectionalStdio(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	process, err := s.Start(context.Background(), ExecutionSpec{
		Command: helperCommand(),
		Env:     map[string]string{"GO_WANT_SANDBOX_HELPER": "echo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer process.Close()
	if _, err := fmt.Fprintln(process.Stdin(), "hello"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(process.Stdout()).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if line != "reply:hello\n" {
		t.Fatalf("reply = %q", line)
	}
	if err := process.Stdin().Close(); err != nil {
		t.Fatal(err)
	}
	result, err := process.Wait()
	if err != nil || result.ExitCode != 0 {
		t.Fatalf("result=%+v error=%v", result, err)
	}
}

func TestLocalStartCancellation(t *testing.T) {
	s := NewLocal("trusted-local", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	process, err := s.Start(ctx, ExecutionSpec{Command: []string{"sleep", "2"}})
	if err != nil {
		t.Fatal(err)
	}
	defer process.Close()
	_, err = process.Wait()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
}

func TestFromConfigWorkspace(t *testing.T) {
	box, err := FromConfig("local", config.Sandbox{Type: "local", Workspace: "/sandbox/workspace"}, "/global/workspace")
	if err != nil {
		t.Fatal(err)
	}
	if got := box.(*Local).workspace; got != "/sandbox/workspace" {
		t.Fatalf("workspace = %q, want sandbox workspace", got)
	}

	box, err = FromConfig("local", config.Sandbox{Type: "local"}, "/global/workspace")
	if err != nil {
		t.Fatal(err)
	}
	if got := box.(*Local).workspace; got != "/global/workspace" {
		t.Fatalf("workspace = %q, want global workspace", got)
	}
}

func helperCommand() []string {
	return []string{os.Args[0], "-test.run=^TestSandboxHelperProcess$"}
}

func TestSandboxHelperProcess(t *testing.T) {
	switch os.Getenv("GO_WANT_SANDBOX_HELPER") {
	case "volume":
		fmt.Fprint(os.Stdout, strings.Repeat("o", 4096), "stdout-tail")
		fmt.Fprint(os.Stderr, strings.Repeat("e", 4096), "stderr-tail")
		os.Exit(7)
	case "continuous":
		chunk := strings.Repeat("x", 32<<10)
		for {
			fmt.Fprint(os.Stdout, chunk)
			fmt.Fprint(os.Stderr, chunk)
		}
	case "echo":
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			fmt.Fprintln(os.Stdout, "reply:"+scanner.Text())
		}
	}
}
