package tool

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"

	"forge/internal/ferr"
	"forge/internal/model"
)

type Registry struct {
	mu      sync.RWMutex
	tools   map[string]Tool
	effects map[string]Effect
}

func NewRegistry() *Registry {
	return &Registry{tools: map[string]Tool{}, effects: map[string]Effect{}}
}

func (r *Registry) Register(t Tool) {
	r.RegisterEffect(t, EffectMutation)
}

func (r *Registry) RegisterEffect(t Tool, effect Effect) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Name()] = t
	r.effects[t.Name()] = effect
}

func (r *Registry) Lookup(name string) (Tool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	if !ok {
		return nil, ferr.Tool("not_found", "unknown tool "+name)
	}
	return t, nil
}

func (r *Registry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (r *Registry) Effect(name string) (Effect, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.tools[name]; !ok {
		return EffectMutation, ferr.Tool("not_found", "unknown tool "+name)
	}
	effect, ok := r.effects[name]
	if !ok {
		return EffectMutation, nil
	}
	return effect, nil
}

func Match(pattern, name string) bool {
	if pattern == name || pattern == "*" {
		return true
	}
	if strings.HasSuffix(pattern, ".*") {
		prefix := strings.TrimSuffix(pattern, ".*")
		return name == prefix || strings.HasPrefix(name, prefix+".")
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
	}
	return false
}

func (r *Registry) Resolve(patterns []string) []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Tool
	seen := map[string]bool{}
	for _, p := range patterns {
		names := make([]string, 0, len(r.tools))
		for name := range r.tools {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			t := r.tools[name]
			if !seen[name] && Match(p, name) {
				out = append(out, t)
				seen[name] = true
			}
		}
	}
	return out
}

func (r *Registry) Specs(patterns []string) []model.ToolSpec {
	tools := r.Resolve(patterns)
	out := make([]model.ToolSpec, 0, len(tools))
	for _, t := range tools {
		out = append(out, model.ToolSpec{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.Schema(),
		})
	}
	return out
}

func (r *Registry) Execute(ctx context.Context, name string, input json.RawMessage, rt Runtime) (Result, error) {
	t, err := r.Lookup(name)
	if err != nil {
		return Result{}, err
	}
	return t.Execute(ctx, input, rt)
}
