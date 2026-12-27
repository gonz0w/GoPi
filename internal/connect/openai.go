package connect

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"forge/internal/config"
	"forge/internal/ferr"
	"forge/internal/httpsecure"
	"forge/internal/model"
	"forge/internal/provider/openai"
)

type OpenAI struct{}

func (OpenAI) ID() string { return "openai" }

func (OpenAI) Open(ep Endpoint, profile, modelID string) (model.Model, error) {
	if err := validateEndpoint(ep); err != nil {
		return nil, err
	}
	return openai.NewWith(profile, modelID, ep.BaseURL, ep.APIKey, ep.Headers), nil
}

func (OpenAI) ListModels(ctx context.Context, ep Endpoint) ([]ModelInfo, error) {
	if err := validateEndpoint(ep); err != nil {
		return nil, err
	}
	base := strings.TrimRight(ep.BaseURL, "/")
	if base == "" {
		return nil, ferr.Provider("models", "missing base_url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	if ep.APIKey != "" && ep.APIKey != "none" {
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	}
	for k, v := range ep.Headers {
		req.Header.Set(k, v)
	}
	target, _ := url.Parse(base)
	credentialed := ep.APIKey != "" && ep.APIKey != "none" || len(ep.Headers) > 0
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{Timeout: 15 * time.Second}
	httpsecure.ConfigureRedirects(client, transport, target, credentialed, ep.Headers)
	resp, err := client.Do(req)
	if err != nil {
		return nil, ferr.Wrap(ferr.KindProvider, "models", err.Error(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, ferr.Provider("models", strings.TrimSpace(string(b)))
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, ferr.Provider("models", err.Error())
	}
	out := make([]ModelInfo, 0, len(body.Data))
	for _, d := range body.Data {
		if d.ID == "" {
			continue
		}
		out = append(out, ModelInfo{ID: d.ID, Name: d.ID})
	}
	return out, nil
}

func validateEndpoint(ep Endpoint) error {
	credentialed := ep.APIKey != "" && ep.APIKey != "none" || len(ep.Headers) > 0
	if err := config.ValidateEndpointURL(ep.BaseURL, credentialed); err != nil {
		return ferr.Config("provider", "base_url: "+err.Error())
	}
	return nil
}
