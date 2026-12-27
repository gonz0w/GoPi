package execution

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"

	"forge/internal/sandbox"
)

type Options struct {
	WorkDir        string
	Timeout        time.Duration
	Env            map[string]string
	MaxOutputBytes int
}

type Result struct {
	ExitCode        int
	Stdout          string
	Stderr          string
	StdoutTruncated bool
	StderrTruncated bool
}

type Runner interface {
	Run(ctx context.Context, command []string, opts Options) (Result, error)
}

type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() (Result, error)
	Close() error
}

type Starter interface {
	Start(ctx context.Context, command []string, opts Options) (Process, error)
}

// SandboxLimits are the policy and runtime constraints applied to every call
// made through a SandboxRunner.
type SandboxLimits struct {
	Workspace      string
	DefaultTimeout time.Duration
	MaxOutputBytes int
	Network        bool
	CPU            float64
	MemoryMB       int
}

type SandboxRunner struct {
	backend sandbox.Sandbox
	limits  SandboxLimits
}

func NewSandbox(backend sandbox.Sandbox, limits SandboxLimits) *SandboxRunner {
	return &SandboxRunner{backend: backend, limits: limits}
}

func (r *SandboxRunner) Run(ctx context.Context, command []string, opts Options) (Result, error) {
	if r == nil || r.backend == nil {
		return Result{}, fmt.Errorf("sandbox runner is not configured")
	}
	res, err := r.backend.Execute(ctx, r.spec(command, opts))
	return mapResult(res), err
}

func (r *SandboxRunner) Start(ctx context.Context, command []string, opts Options) (Process, error) {
	if r == nil || r.backend == nil {
		return nil, fmt.Errorf("sandbox runner is not configured")
	}
	process, err := r.backend.Start(ctx, r.spec(command, opts))
	if err != nil {
		return nil, err
	}
	return &sandboxProcess{process: process}, nil
}

func (r *SandboxRunner) spec(command []string, opts Options) sandbox.ExecutionSpec {
	spec := sandbox.ExecutionSpec{
		Command:        append([]string(nil), command...),
		Env:            opts.Env,
		WorkDir:        opts.WorkDir,
		Timeout:        opts.Timeout,
		MaxOutputBytes: opts.MaxOutputBytes,
		Network:        r.limits.Network,
		CPU:            r.limits.CPU,
		MemoryMB:       r.limits.MemoryMB,
	}
	if spec.WorkDir == "" {
		spec.WorkDir = r.limits.Workspace
	}
	if spec.Timeout == 0 || r.limits.DefaultTimeout > 0 && r.limits.DefaultTimeout < spec.Timeout {
		spec.Timeout = r.limits.DefaultTimeout
	}
	if spec.MaxOutputBytes <= 0 || r.limits.MaxOutputBytes > 0 && r.limits.MaxOutputBytes < spec.MaxOutputBytes {
		spec.MaxOutputBytes = r.limits.MaxOutputBytes
	}
	return spec
}

func mapResult(res sandbox.ExecutionResult) Result {
	return Result{
		ExitCode:        res.ExitCode,
		Stdout:          res.Stdout,
		Stderr:          res.Stderr,
		StdoutTruncated: res.StdoutTruncated,
		StderrTruncated: res.StderrTruncated,
	}
}

type sandboxProcess struct{ process sandbox.Process }

func (p *sandboxProcess) Stdin() io.WriteCloser { return p.process.Stdin() }
func (p *sandboxProcess) Stdout() io.ReadCloser { return p.process.Stdout() }
func (p *sandboxProcess) Close() error          { return p.process.Close() }
func (p *sandboxProcess) Wait() (Result, error) {
	res, err := p.process.Wait()
	return mapResult(res), err
}

func Shell(command string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd", "/C", command}
	}
	return []string{"sh", "-c", command}
}

type Host struct {
	local *sandbox.Local
}

func NewHost(workspace string) *Host {
	return &Host{local: sandbox.NewLocal("host", workspace)}
}

func (h *Host) Run(ctx context.Context, command []string, opts Options) (Result, error) {
	res, err := h.local.Execute(ctx, sandbox.ExecutionSpec{
		Command:        command,
		Env:            opts.Env,
		WorkDir:        opts.WorkDir,
		Timeout:        opts.Timeout,
		MaxOutputBytes: opts.MaxOutputBytes,
	})
	return Result{
		ExitCode:        res.ExitCode,
		Stdout:          res.Stdout,
		Stderr:          res.Stderr,
		StdoutTruncated: res.StdoutTruncated,
		StderrTruncated: res.StderrTruncated,
	}, err
}

func (h *Host) Start(ctx context.Context, command []string, opts Options) (Process, error) {
	process, err := h.local.Start(ctx, sandbox.ExecutionSpec{
		Command: command, Env: opts.Env, WorkDir: opts.WorkDir, Timeout: opts.Timeout, MaxOutputBytes: opts.MaxOutputBytes,
	})
	if err != nil {
		return nil, err
	}
	return &sandboxProcess{process: process}, nil
}
