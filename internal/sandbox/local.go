package sandbox

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

type Local struct {
	name      string
	workspace string
}

func NewLocal(name, workspace string) *Local {
	return &Local{name: name, workspace: workspace}
}

func (l *Local) Name() string { return l.name }

func (l *Local) Start(ctx context.Context, spec ExecutionSpec) (Process, error) {
	if len(spec.Command) == 0 {
		return nil, errors.New("command is required")
	}
	var cancel context.CancelFunc
	if spec.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	cmd := exec.CommandContext(ctx, spec.Command[0], spec.Command[1:]...)
	cmd.Dir = spec.WorkDir
	if cmd.Dir == "" {
		cmd.Dir = l.workspace
	}
	if spec.Env != nil {
		cmd.Env = cmd.Environ()
		for k, v := range spec.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	cmd.Cancel = kill
	return startManagedProcess(ctx, cmd, cancel, spec.MaxOutputBytes, kill, nil)
}

func (l *Local) Execute(ctx context.Context, spec ExecutionSpec) (ExecutionResult, error) {
	if len(spec.Command) == 0 {
		return ExecutionResult{}, nil
	}
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, spec.Command[0], spec.Command[1:]...)
	wd := spec.WorkDir
	if wd == "" {
		wd = l.workspace
	}
	cmd.Dir = wd
	if spec.Env != nil {
		env := cmd.Environ()
		for k, v := range spec.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	stdout := newBoundedWriter(spec.MaxOutputBytes)
	stderr := newBoundedWriter(spec.MaxOutputBytes)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	res := ExecutionResult{
		Stdout:          stdout.String(),
		Stderr:          stderr.String(),
		StdoutTruncated: stdout.Truncated(),
		StderrTruncated: stderr.Truncated(),
	}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	} else if err != nil {
		res.ExitCode = 1
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return res, err
		}
	}
	return res, nil
}

func DefaultTimeout(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return 5 * time.Minute
}
