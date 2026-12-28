package mtplx

import (
	"context"

	"forge/internal/model"
	"forge/internal/provider/openai"
)

type Client struct {
	openai *openai.Client
}

func New(id, modelName, baseURL, apiKey string) *Client {
	return NewWith(id, modelName, baseURL, apiKey, nil)
}

func NewWith(id, modelName, baseURL, apiKey string, headers map[string]string) *Client {
	return &Client{openai: openai.NewWith(id, modelName, baseURL, apiKey, headers)}
}

func (c *Client) LocalContextModel() model.Model {
	local, ok := c.openai.LocalContextModel().(*openai.Client)
	if !ok {
		return nil
	}
	return &Client{openai: local}
}

func (c *Client) ID() string { return c.openai.ID() }

func (c *Client) Stream(ctx context.Context, request model.Request) (<-chan model.ModelEvent, error) {
	headers := requestHeaders(request)
	return c.openai.StreamWithHeaders(ctx, request, headers)
}

func (c *Client) CountTokens(ctx context.Context, request model.Request) (int, error) {
	return c.openai.CountAnthropicTokens(ctx, request, requestHeaders(request))
}

func requestHeaders(request model.Request) map[string]string {
	headers := map[string]string{}
	if request.SessionID != "" {
		headers["X-MTPLX-Session-ID"] = request.SessionID
	}
	if request.RequestID != "" {
		headers["X-MTPLX-Request-ID"] = request.RequestID
	}
	return headers
}

func (c *Client) Capabilities() model.Capabilities {
	return model.Capabilities{
		ExactTokenCount:  true,
		StructuredOutput: true,
		SessionAffinity:  true,
		CacheTelemetry:   true,
		Embeddings:       false,
		Reranking:        false,
	}
}
