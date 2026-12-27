package sandbox

import (
	"context"
	"io"
	"sync"
	"time"

	"forge/internal/config"
	"forge/internal/ferr"
)

type ExecutionSpec struct {
	Command        []string
	Env            map[string]string
	WorkDir        string
	Timeout        time.Duration
	Network        bool
	CPU            float64
	MemoryMB       int
	Mounts         []Mount
	MaxOutputBytes int
}

type Mount struct {
	Source string
	Target string
	RW     bool
}

type ExecutionResult struct {
	ExitCode        int
	Stdout          string
	Stderr          string
	StdoutTruncated bool
	StderrTruncated bool
}

type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() (ExecutionResult, error)
	Close() error
}

type Sandbox interface {
	Name() string
	Execute(ctx context.Context, spec ExecutionSpec) (ExecutionResult, error)
	Start(ctx context.Context, spec ExecutionSpec) (Process, error)
}

type Registry struct {
	mu    sync.RWMutex
	boxes map[string]Sandbox
}

func NewRegistry() *Registry {
	return &Registry{boxes: map[string]Sandbox{}}
}

func (r *Registry) Register(name string, s Sandbox) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.boxes[name] = s
}

func (r *Registry) Get(name string) (Sandbox, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if name == "" {
		return nil, ferr.Sandbox("required", "sandbox name is required")
	}
	s, ok := r.boxes[name]
	if !ok {
		return nil, ferr.Sandbox("not_found", "unknown sandbox "+name)
	}
	return s, nil
}

func FromConfig(name string, cfg config.Sandbox, workspace string) (Sandbox, error) {
	if cfg.Workspace != "" {
		workspace = cfg.Workspace
	}
	switch cfg.Type {
	case "", "local":
		return NewLocal(name, workspace), nil
	case "container":
		return NewContainer(name, cfg, workspace), nil
	default:
		return nil, ferr.Sandbox("unsupported", "sandbox type "+cfg.Type)
	}
}
