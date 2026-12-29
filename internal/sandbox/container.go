package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"forge/internal/config"
	"forge/internal/ferr"
)

type Container struct {
	name      string
	cfg       config.Sandbox
	workspace string
}

func NewContainer(name string, cfg config.Sandbox, workspace string) *Container {
	return &Container{name: name, cfg: cfg, workspace: workspace}
}

func (c *Container) Name() string { return c.name }

func (c *Container) runArgs(name string) []string {
	args := []string{"run", "--rm", "-i", "--name", name}
	if strings.HasPrefix(c.cfg.Image, "sha256:") {
		args = append(args, "--pull=never")
	}
	return args
}

func (c *Container) Start(ctx context.Context, spec ExecutionSpec) (Process, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, ferr.Sandbox("docker", "docker not available")
	}
	if c.cfg.Image == "" {
		return nil, ferr.Sandbox("image", "container sandbox missing image")
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return nil, err
	}
	name := "forge-" + hex.EncodeToString(suffix[:])
	args := c.runArgs(name)
	net := containerNetworkEnabled(spec.Network, c.cfg.Network)
	if !net {
		args = append(args, "--network", "none")
	}
	mem := spec.MemoryMB
	if mem == 0 {
		mem = c.cfg.MemoryMB
	}
	if mem > 0 {
		args = append(args, "--memory", strconv.Itoa(mem)+"m")
	}
	cpu := spec.CPU
	if cpu == 0 {
		cpu = c.cfg.CPU
	}
	if cpu > 0 {
		args = append(args, "--cpus", fmt.Sprintf("%g", cpu))
	}
	wd := spec.WorkDir
	if wd == "" {
		wd = c.workspace
	}
	args = append(args, "-v", wd+":/workspace", "-w", "/workspace")
	for _, m := range spec.Mounts {
		mount := m.Source + ":" + m.Target
		if !m.RW {
			mount += ":ro"
		}
		args = append(args, "-v", mount)
	}
	for k, v := range spec.Env {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, c.cfg.Image)
	args = append(args, spec.Command...)

	var cancel context.CancelFunc
	if spec.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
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
	var cleanupOnce sync.Once
	var cleanupErr error
	cleanup := func() error {
		cleanupOnce.Do(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			cleanupErr = exec.CommandContext(cleanupCtx, "docker", "rm", "-f", name).Run()
			var exitErr *exec.ExitError
			if errors.As(cleanupErr, &exitErr) {
				cleanupErr = nil
			}
		})
		return cleanupErr
	}
	return startManagedProcess(ctx, cmd, cancel, spec.MaxOutputBytes, kill, cleanup)
}

func (c *Container) Execute(ctx context.Context, spec ExecutionSpec) (ExecutionResult, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return ExecutionResult{}, ferr.Sandbox("docker", "docker not available")
	}
	if c.cfg.Image == "" {
		return ExecutionResult{}, ferr.Sandbox("image", "container sandbox missing image")
	}
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return ExecutionResult{}, err
	}
	name := "forge-" + hex.EncodeToString(suffix[:])
	args := c.runArgs(name)
	net := containerNetworkEnabled(spec.Network, c.cfg.Network)
	if !net {
		args = append(args, "--network", "none")
	}
	mem := spec.MemoryMB
	if mem == 0 {
		mem = c.cfg.MemoryMB
	}
	if mem > 0 {
		args = append(args, "--memory", strconv.Itoa(mem)+"m")
	}
	cpu := spec.CPU
	if cpu == 0 {
		cpu = c.cfg.CPU
	}
	if cpu > 0 {
		args = append(args, "--cpus", fmt.Sprintf("%g", cpu))
	}
	wd := spec.WorkDir
	if wd == "" {
		wd = c.workspace
	}
	args = append(args, "-v", wd+":/workspace", "-w", "/workspace")
	for _, m := range spec.Mounts {
		flag := m.Source + ":" + m.Target
		if !m.RW {
			flag += ":ro"
		}
		args = append(args, "-v", flag)
	}
	for k, v := range spec.Env {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, c.cfg.Image)
	args = append(args, spec.Command...)
	cmd := exec.CommandContext(ctx, "docker", args...)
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
		// Stopping the CLI does not stop the daemon's container.
		if cmd.Process != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run(); err != nil {
				return res, errors.Join(ctx.Err(), ferr.Sandbox("docker", "container cleanup unconfirmed"))
			}
		}
		return res, ctx.Err()
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return res, err
		}
	}
	return res, nil
}

func containerNetworkEnabled(requested bool, configured *bool) bool {
	return requested && (configured == nil || *configured)
}
