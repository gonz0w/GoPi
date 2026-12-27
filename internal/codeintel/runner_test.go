package codeintel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forge/internal/execution"
)

type runnerCall struct {
	command []string
	options execution.Options
}

type fakeRunner struct {
	calls []runnerCall
	run   func(context.Context, []string, execution.Options) (execution.Result, error)
}

func (r *fakeRunner) Run(ctx context.Context, command []string, options execution.Options) (execution.Result, error) {
	r.calls = append(r.calls, runnerCall{command: append([]string(nil), command...), options: options})
	if r.run != nil {
		return r.run(ctx, command, options)
	}
	return execution.Result{}, nil
}

func TestFormatAndDiagnoseUseRunnerResultsAndOptions(t *testing.T) {
	workspace := t.TempDir()
	runner := &fakeRunner{run: func(_ context.Context, command []string, _ execution.Options) (execution.Result, error) {
		switch command[0] {
		case "gofmt":
			return execution.Result{ExitCode: 7, Stderr: "format failed"}, nil
		case "go":
			return execution.Result{ExitCode: 2, Stderr: "main.go:12: compile failed"}, nil
		default:
			t.Fatalf("unexpected command %v", command)
			return execution.Result{}, nil
		}
	}}
	catalog := LoadWithRunner(workspace, runner)

	formatted, err := catalog.Format(context.Background(), "main.go")
	if err == nil || formatted != "format failed" {
		t.Fatalf("format output=%q err=%v", formatted, err)
	}
	diagnostics, code, err := catalog.Diagnose(context.Background(), "main.go")
	if err != nil || code != 2 || diagnostics != "main.go:12: compile failed" {
		t.Fatalf("diagnose output=%q code=%d err=%v", diagnostics, code, err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls=%+v", runner.calls)
	}
	for _, call := range runner.calls {
		if call.options.WorkDir != workspace || call.options.MaxOutputBytes <= 0 {
			t.Fatalf("runner options=%+v", call.options)
		}
	}
}

func TestDiagnoseUnknownPathDoesNotRunAnyLanguage(t *testing.T) {
	runner := &fakeRunner{run: func(_ context.Context, command []string, _ execution.Options) (execution.Result, error) {
		t.Fatalf("unexpected command %v", command)
		return execution.Result{}, nil
	}}
	catalog := LoadWithRunner(t.TempDir(), runner)
	for _, path := range []string{"", "README.md", "notes.txt"} {
		out, code, err := catalog.Diagnose(context.Background(), path)
		if err != nil || code != 0 {
			t.Fatalf("path=%q output=%q code=%d err=%v", path, out, code, err)
		}
		if !strings.Contains(out, "no diagnose command") {
			t.Fatalf("path=%q output=%q", path, out)
		}
	}
	if len(runner.calls) != 0 {
		t.Fatalf("calls=%+v", runner.calls)
	}
}

func TestDiagnosePropagatesCancellation(t *testing.T) {
	runner := &fakeRunner{run: func(ctx context.Context, _ []string, _ execution.Options) (execution.Result, error) {
		return execution.Result{}, ctx.Err()
	}}
	catalog := LoadWithRunner(t.TempDir(), runner)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, code, err := catalog.Diagnose(ctx, "main.go")
	if !errors.Is(err, context.Canceled) || code != 1 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestConfiguredOutlineAndCtagsUseCatalogRunner(t *testing.T) {
	workspace := t.TempDir()
	configuredPath := filepath.Join(workspace, "sample.custom")
	ctagsPath := filepath.Join(workspace, "sample.legacy")
	for _, path := range []string{configuredPath, ctagsPath} {
		if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runner := &fakeRunner{run: func(_ context.Context, command []string, _ execution.Options) (execution.Result, error) {
		switch command[0] {
		case "outline-never-installed":
			return execution.Result{Stdout: "Configured\tfunction\t4\tsample.custom\n"}, nil
		case "ctags":
			if len(command) > 3 {
				return execution.Result{ExitCode: 1, Stderr: "unsupported format"}, nil
			}
			return execution.Result{Stdout: "Legacy function 8 sample.legacy\n"}, nil
		default:
			t.Fatalf("unexpected command %v", command)
			return execution.Result{}, nil
		}
	}}
	catalog := LoadWithRunner(workspace, runner)
	catalog.langs = map[string]Lang{
		"configured": {Globs: []string{"**/*.custom"}, Outline: "command", Command: []string{"outline-never-installed", "--tabs"}},
		"legacy":     {Globs: []string{"**/*.legacy"}, Outline: "ctags"},
	}

	configured, err := catalog.OutlineFile(configuredPath)
	if err != nil || len(configured) != 1 || configured[0].Name != "Configured" {
		t.Fatalf("configured=%+v err=%v", configured, err)
	}
	legacy, err := catalog.OutlineFile(ctagsPath)
	if err != nil || len(legacy) != 1 || legacy[0].Name != "Legacy" {
		t.Fatalf("legacy=%+v err=%v", legacy, err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls=%+v", runner.calls)
	}
	if got := runner.calls[0].command; !reflect.DeepEqual(got, []string{"outline-never-installed", "--tabs", "sample.custom"}) {
		t.Fatalf("configured command=%v", got)
	}
	if got := runner.calls[2].command; !reflect.DeepEqual(got, []string{"ctags", "-x", "sample.legacy"}) {
		t.Fatalf("fallback command=%v", got)
	}
	for _, call := range runner.calls {
		if call.options.WorkDir != workspace || call.options.MaxOutputBytes <= 0 {
			t.Fatalf("runner options=%+v", call.options)
		}
	}
}

func TestConfiguredOutlinePropagatesRunnerErrorWithoutHostFallback(t *testing.T) {
	want := errors.New("sandbox unavailable")
	runner := &fakeRunner{run: func(context.Context, []string, execution.Options) (execution.Result, error) {
		return execution.Result{}, want
	}}
	workspace := t.TempDir()
	path := filepath.Join(workspace, "sample.custom")
	if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := LoadWithRunner(workspace, runner)
	catalog.langs = map[string]Lang{"configured": {
		Globs: []string{"**/*.custom"}, Outline: "command", Command: []string{"outline-never-installed"},
	}}
	_, err := catalog.OutlineFile(path)
	if !errors.Is(err, want) || len(runner.calls) != 1 || !strings.Contains(runner.calls[0].command[0], "never-installed") {
		t.Fatalf("calls=%+v err=%v", runner.calls, err)
	}
}

func TestBundledChecksDoNotAcquirePackages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := &fakeRunner{}
	c := LoadTrustedWithRunner(t.TempDir(), false, r)
	_, _, _ = c.Diagnose(t.Context(), "sample.go")
	if len(r.calls) != 1 || r.calls[0].options.Env["GOPROXY"] != "off" || r.calls[0].options.Env["GOTOOLCHAIN"] != "local" {
		t.Fatal("online Go check")
	}
	for _, file := range []string{"sample.ts", "sample.js"} {
		_, lang, ok := c.LangFor(file)
		if !ok || lang.Format[0] != "prettier" || len(lang.Diagnose) > 0 && lang.Diagnose[0] != "tsc" {
			t.Fatal("implicit Node acquisition")
		}
	}
}
