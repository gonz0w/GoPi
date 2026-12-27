package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"forge/internal/codeintel"
	"forge/internal/execution"
)

type hookRunner struct {
	commands [][]string
	run      func(context.Context, []string, execution.Options) (execution.Result, error)
}

func (r *hookRunner) Run(ctx context.Context, command []string, options execution.Options) (execution.Result, error) {
	r.commands = append(r.commands, append([]string(nil), command...))
	if options.WorkDir == "" || options.MaxOutputBytes <= 0 {
		return execution.Result{}, errors.New("missing execution options")
	}
	if r.run != nil {
		return r.run(ctx, command, options)
	}
	return execution.Result{}, nil
}

func TestMatch(t *testing.T) {
	if !match("**/*", "foo.go") || !match("*.go", "x.go") {
		t.Fatal("match")
	}
	if match("*.go", "x.ts") {
		t.Fatal("ts")
	}
}

func TestHooksUseCallScopedRunnerForFormatDiagnoseAndDirtyCheck(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	host := &hookRunner{}
	intel := codeintel.LoadWithRunner(workspace, host)
	catalog := LoadWithRunner(workspace, intel, host)
	scoped := &hookRunner{run: func(_ context.Context, command []string, _ execution.Options) (execution.Result, error) {
		switch command[0] {
		case "gofmt", "go":
			return execution.Result{}, nil
		case "git":
			return execution.Result{Stdout: " M file.go\n?? other.go\n"}, nil
		default:
			t.Fatalf("unexpected command %v", command)
			return execution.Result{}, nil
		}
	}}

	if got := catalog.RunWithRunner(context.Background(), scoped, OnAfterWrite, "file.go"); got != "formatted file.go" {
		t.Fatalf("format hook=%q", got)
	}
	if got := catalog.RunWithRunner(context.Background(), scoped, OnAfterProve, "file.go"); got != "diagnose: ok" {
		t.Fatalf("diagnose hook=%q", got)
	}
	if got := catalog.RunWithRunner(context.Background(), scoped, OnBeforeDo, ""); got != "git: 2 dirty paths" {
		t.Fatalf("dirty hook=%q", got)
	}
	if len(scoped.commands) != 3 || len(host.commands) != 0 {
		t.Fatalf("scoped=%v host=%v", scoped.commands, host.commands)
	}
}

func TestHookRunnerErrorsAndCancellationAreReported(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	want := errors.New("command denied")
	runner := &hookRunner{run: func(context.Context, []string, execution.Options) (execution.Result, error) {
		return execution.Result{}, want
	}}
	catalog := LoadWithRunner(workspace, codeintel.LoadWithRunner(workspace, runner), runner)
	if got := catalog.Run(context.Background(), OnAfterWrite, "file.go"); !strings.Contains(got, want.Error()) {
		t.Fatalf("format denial=%q", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := &hookRunner{run: func(ctx context.Context, _ []string, _ execution.Options) (execution.Result, error) {
		return execution.Result{}, ctx.Err()
	}}
	if got := catalog.RunWithRunner(ctx, canceled, OnBeforeDo, ""); !strings.Contains(got, context.Canceled.Error()) {
		t.Fatalf("dirty cancellation=%q", got)
	}
}
