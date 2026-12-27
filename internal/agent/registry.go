package agent

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"forge/internal/config"
)

type Registry struct {
	mu     sync.RWMutex
	agents map[string]Agent
}

func NewRegistry() *Registry {
	return &Registry{agents: map[string]Agent{}}
}

func (r *Registry) Register(a Agent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agents[a.Name] = a
}

func (r *Registry) Get(name string) (Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if name == "" {
		name = "default"
	}
	a, ok := r.agents[name]
	if !ok {
		return Agent{}, fmt.Errorf("unknown agent %q", name)
	}
	return a, nil
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.agents))
	for k := range r.agents {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func FromConfig(name string, c config.Agent) Agent {
	a := Agent{
		Name:           name,
		Model:          c.Model,
		SystemPrompt:   c.SystemPrompt,
		Tools:          append([]string{}, c.Tools...),
		Policy:         c.Policy,
		Sandbox:        c.Sandbox,
		LifecycleGated: c.LifecycleGated,
		Temperature:    c.Temperature,
		MaxTokens:      c.MaxTokens,
		MaxTurns:       c.MaxTurns,
		Skills:         append([]string{}, c.Skills...),
	}
	if a.MaxTurns <= 0 {
		a.MaxTurns = 32
	}
	if c.Timeout != "" {
		if d, err := time.ParseDuration(c.Timeout); err == nil {
			a.Timeout = d
		}
	}
	return a
}
