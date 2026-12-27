package connect

import (
	"context"

	"forge/internal/ferr"
	"forge/internal/model"
)

type Protocol interface {
	ID() string
	ListModels(ctx context.Context, ep Endpoint) ([]ModelInfo, error)
	Open(ep Endpoint, profile, modelID string) (model.Model, error)
}

type Registry struct {
	protos map[string]Protocol
}

func NewRegistry() *Registry {
	r := &Registry{protos: map[string]Protocol{}}
	r.Register(OpenAI{})
	r.Register(MTPLX{})
	return r
}

func (r *Registry) Register(p Protocol) {
	if r.protos == nil {
		r.protos = map[string]Protocol{}
	}
	r.protos[p.ID()] = p
}

func (r *Registry) Get(id string) (Protocol, error) {
	if id == "" {
		id = "openai"
	}
	p, ok := r.protos[id]
	if !ok {
		return nil, ferr.Config("protocol", "unknown protocol "+id)
	}
	return p, nil
}
