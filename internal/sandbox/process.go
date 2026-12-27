package sandbox

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"sync"
)

type managedProcess struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	stderr  *boundedWriter
	ctx     context.Context
	cancel  context.CancelFunc
	kill    func() error
	cleanup func() error

	waitOnce  sync.Once
	done      chan struct{}
	result    ExecutionResult
	err       error
	closeOnce sync.Once
	closeErr  error
}

func startManagedProcess(ctx context.Context, cmd *exec.Cmd, cancel context.CancelFunc, maxOutput int, kill, cleanup func() error) (Process, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, err
	}
	stderr := newBoundedWriter(maxOutput)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		cancel()
		return nil, err
	}
	return &managedProcess{
		cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, ctx: ctx, cancel: cancel,
		kill: kill, cleanup: cleanup, done: make(chan struct{}),
	}, nil
}

func (p *managedProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *managedProcess) Stdout() io.ReadCloser { return p.stdout }

func (p *managedProcess) Wait() (ExecutionResult, error) {
	p.waitOnce.Do(func() {
		err := p.cmd.Wait()
		p.result.Stderr = p.stderr.String()
		p.result.StderrTruncated = p.stderr.Truncated()
		if p.cmd.ProcessState != nil {
			p.result.ExitCode = p.cmd.ProcessState.ExitCode()
		} else if err != nil {
			p.result.ExitCode = 1
		}
		if p.ctx.Err() != nil {
			p.err = p.ctx.Err()
			if p.cleanup != nil {
				p.err = errors.Join(p.err, p.cleanup())
			}
		} else if err != nil {
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				p.err = err
			}
		}
		p.cancel()
		close(p.done)
	})
	<-p.done
	return p.result, p.err
}

func (p *managedProcess) Close() error {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		if p.cleanup != nil {
			p.closeErr = errors.Join(p.closeErr, p.cleanup())
		}
		if p.kill != nil {
			p.closeErr = errors.Join(p.closeErr, p.kill())
		}
		_, err := p.Wait()
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			p.closeErr = errors.Join(p.closeErr, err)
		}
		_ = p.stdout.Close()
	})
	return p.closeErr
}
