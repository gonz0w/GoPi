package connect

import (
	"context"

	"forge/internal/model"
	"forge/internal/provider/mtplx"
)

type MTPLX struct{}

func (MTPLX) ID() string { return "mtplx" }

func (MTPLX) Open(ep Endpoint, profile, modelID string) (model.Model, error) {
	if err := validateEndpoint(ep); err != nil {
		return nil, err
	}
	return mtplx.NewWith(profile, modelID, ep.BaseURL, ep.APIKey, ep.Headers), nil
}

func (MTPLX) ListModels(ctx context.Context, ep Endpoint) ([]ModelInfo, error) {
	return (OpenAI{}).ListModels(ctx, ep)
}
