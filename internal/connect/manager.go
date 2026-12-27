package connect

import (
	"context"
	"os"
	"path/filepath"
	"sort"

	"forge/internal/config"
	"forge/internal/execution"
	"forge/internal/ferr"
	"forge/internal/model"
)

type Manager struct {
	Catalog *Catalog
	Store   *Store
	Protos  *Registry
	Runner  execution.Runner
}

type Status struct {
	Connection string
	Provider   string
	Model      string
}

func Open(workspace, storeDir string, runner execution.Runner) (*Manager, error) {
	var userDirs []string
	if home, err := os.UserHomeDir(); err == nil {
		userDirs = append(userDirs, filepath.Join(home, ".forge", "providers"))
	}
	cat, err := LoadCatalog(userDirs...)
	if err != nil {
		return nil, err
	}
	if workspace != "" {
		for _, dir := range []string{filepath.Join(workspace, "providers"), filepath.Join(workspace, ".forge", "providers")} {
			if sameCatalogDir(dir, userDirs) {
				continue
			}
			if err := cat.loadDir(dir, false, false); err != nil {
				return nil, err
			}
		}
	}
	st, err := OpenStore(storeDir)
	if err != nil {
		return nil, err
	}
	return &Manager{Catalog: cat, Store: st, Protos: NewRegistry(), Runner: runner}, nil
}

func sameCatalogDir(dir string, others []string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	for _, other := range others {
		otherAbs, err := filepath.Abs(other)
		if err == nil && abs == otherAbs {
			return true
		}
	}
	return false
}

func (m *Manager) Providers() []Spec {
	return m.Catalog.List()
}

func (m *Manager) Status() Status {
	c, _, ok := m.Store.Active()
	if !ok {
		return Status{}
	}
	return Status{Connection: c.ID, Provider: c.Provider, Model: c.Model}
}

func (m *Manager) Endpoint(ctx context.Context, c Connection, secret string) (Endpoint, error) {
	spec, err := m.Catalog.Get(c.Provider)
	if err != nil {
		return Endpoint{}, err
	}
	auth, err := authByID(spec, c.Auth)
	if err != nil {
		return Endpoint{}, err
	}
	base := c.BaseURL
	if base == "" {
		base = spec.BaseURL
	}
	potentialCredentials := authMayProvideCredentials(auth, secret) || len(spec.Headers) > 0 || len(c.Headers) > 0
	if err := config.ValidateEndpointURL(base, potentialCredentials); err != nil {
		return Endpoint{}, ferr.Config("provider", "base_url: "+err.Error())
	}
	token, extra, err := ResolveAuth(ctx, m.Runner, auth, secret)
	if err != nil {
		return Endpoint{}, err
	}
	headers := copyHeaders(spec.Headers)
	for k, v := range extra {
		headers[k] = v
	}
	for k, v := range c.Headers {
		headers[k] = v
	}
	if err := config.ValidateEndpointURL(base, token != "" && token != "none" || len(headers) > 0); err != nil {
		return Endpoint{}, ferr.Config("provider", "base_url: "+err.Error())
	}
	return Endpoint{BaseURL: base, APIKey: token, Headers: headers}, nil
}

func authMayProvideCredentials(spec AuthSpec, secret string) bool {
	if len(spec.Headers) > 0 {
		return true
	}
	if spec.Type != "" && spec.Type != "api_key" {
		return true
	}
	if secret != "" {
		return true
	}
	if spec.Env != "" && os.Getenv(spec.Env) != "" {
		return true
	}
	return !spec.Optional
}

func (m *Manager) ListModels(ctx context.Context, c Connection, secret string) ([]ModelInfo, error) {
	spec, err := m.Catalog.Get(c.Provider)
	if err != nil {
		return nil, err
	}
	ep, err := m.Endpoint(ctx, c, secret)
	if err != nil {
		return fallbackModels(spec), err
	}
	proto, err := m.Protos.Get(spec.Protocol)
	if err != nil {
		return fallbackModels(spec), err
	}
	listed, err := proto.ListModels(ctx, ep)
	if err != nil || len(listed) == 0 {
		fb := fallbackModels(spec)
		if len(fb) > 0 {
			return fb, nil
		}
		return nil, err
	}
	return listed, nil
}

func (m *Manager) OpenModel(ctx context.Context, c Connection, secret, modelID string) (model.Model, error) {
	spec, err := m.Catalog.Get(c.Provider)
	if err != nil {
		return nil, err
	}
	ep, err := m.Endpoint(ctx, c, secret)
	if err != nil {
		return nil, err
	}
	proto, err := m.Protos.Get(spec.Protocol)
	if err != nil {
		return nil, err
	}
	if modelID == "" {
		modelID = c.Model
	}
	if modelID == "" && len(spec.Models.Defaults) > 0 {
		modelID = spec.Models.Defaults[0]
	}
	if modelID == "" {
		return nil, ferr.Config("model", "no model selected")
	}
	return proto.Open(ep, c.ID, modelID)
}

func (m *Manager) Connect(ctx context.Context, specID, authID, baseURL, secret, modelID string) (Connection, error) {
	spec, err := m.Catalog.Get(specID)
	if err != nil {
		return Connection{}, err
	}
	if authID == "" && len(spec.Auth) > 0 {
		authID = spec.Auth[0].ID
		if authID == "" {
			authID = spec.Auth[0].Type
		}
	}
	c := Connection{
		ID:       spec.ID,
		Provider: spec.ID,
		Auth:     authID,
		BaseURL:  baseURL,
		Model:    modelID,
	}
	if c.BaseURL == "" {
		c.BaseURL = spec.BaseURL
	}
	if _, err := m.Endpoint(ctx, c, secret); err != nil {
		return Connection{}, err
	}
	if modelID == "" {
		models, _ := m.ListModels(ctx, c, secret)
		if len(models) > 0 {
			c.Model = models[0].ID
		}
	}
	if err := m.Store.Save(c, secret); err != nil {
		return Connection{}, err
	}
	c.ID = spec.ID
	return c, nil
}

func authByID(spec Spec, id string) (AuthSpec, error) {
	if len(spec.Auth) == 0 {
		return AuthSpec{Type: "api_key"}, nil
	}
	if id == "" {
		return spec.Auth[0], nil
	}
	for _, a := range spec.Auth {
		if a.ID == id || a.Type == id {
			return a, nil
		}
	}
	return AuthSpec{}, ferr.Config("auth", "unknown auth method "+id)
}

func fallbackModels(spec Spec) []ModelInfo {
	out := make([]ModelInfo, 0, len(spec.Models.Defaults))
	for _, id := range spec.Models.Defaults {
		out = append(out, ModelInfo{ID: id, Name: id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
