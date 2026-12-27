package setup

import (
	"context"
	"strings"
	"testing"

	"forge/internal/execution"
)

type installRunner struct {
	ctx     context.Context
	command []string
	opts    execution.Options
	result  execution.Result
	err     error
}

func (r *installRunner) Run(ctx context.Context, command []string, opts execution.Options) (execution.Result, error) {
	r.ctx, r.command, r.opts = ctx, command, opts
	return r.result, r.err
}

func TestInstallUsesInjectedRunner(t *testing.T) {
	ctx := context.Background()
	runner := &installRunner{result: execution.Result{Stdout: "installed\n", Stderr: "warning\n"}}
	out, err := Install(ctx, runner, "/workspace", "install thing")
	if err != nil {
		t.Fatal(err)
	}
	if out != "installed\nwarning" {
		t.Fatalf("output=%q", out)
	}
	if runner.ctx != ctx || runner.opts.WorkDir != "/workspace" || runner.opts.MaxOutputBytes != 1<<20 {
		t.Fatalf("runner call: ctx=%v opts=%+v", runner.ctx, runner.opts)
	}
	if len(runner.command) != 3 || runner.command[2] != "install thing" {
		t.Fatalf("command=%q", runner.command)
	}
}

func TestInstallReportsNonzeroExitAndClipsOutput(t *testing.T) {
	runner := &installRunner{result: execution.Result{ExitCode: 9, Stdout: strings.Repeat("x", 3000)}}
	out, err := Install(context.Background(), runner, "/workspace", "fail")
	if err == nil {
		t.Fatal("expected exit error")
	}
	if len(out) != 2000 {
		t.Fatalf("output length=%d", len(out))
	}
}
