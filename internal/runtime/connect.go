package runtime

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"forge/internal/connect"
)

func (rt *Runtime) initConnect() error {
	dir := ""
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, ".forge")
	}
	mgr, err := connect.Open(rt.Cfg.Runtime.Workspace, dir, rt.Host)
	if err != nil {
		return err
	}
	rt.Connect = mgr
	c, secret, ok := mgr.Store.Active()
	if !ok {
		return nil
	}
	if err := rt.applyConnection(context.Background(), c, secret); err != nil {
		return err
	}
	slog.Info("active connection loaded", "connection", c.ID, "provider", c.Provider, "model", c.Model)
	return nil
}

func (rt *Runtime) applyConnection(ctx context.Context, c connect.Connection, secret string) error {
	m, err := rt.Connect.OpenModel(ctx, c, secret, c.Model)
	if err != nil {
		return err
	}
	name := c.ID
	if name == "" {
		name = c.Provider
	}
	rt.Models.Register(name, m)
	rt.Models.Register("default", m)
	if a, err := rt.Agents.Get("default"); err == nil {
		a.Model = name
		rt.Agents.Register(a)
	}
	return nil
}

func (rt *Runtime) Activate(ctx context.Context, specID, authID, baseURL, secret, modelID string) (connect.Connection, error) {
	c, err := rt.Connect.Connect(ctx, specID, authID, baseURL, secret, modelID)
	if err != nil {
		return connect.Connection{}, err
	}
	if err := rt.applyConnection(ctx, c, secret); err != nil {
		return c, err
	}
	return c, nil
}

func (rt *Runtime) SelectModel(ctx context.Context, modelID string) error {
	if rt.Connect == nil {
		return rt.setProfile(modelID)
	}
	c, secret, ok := rt.Connect.Store.Active()
	if !ok {
		return rt.setProfile(modelID)
	}
	c.Model = modelID
	if err := rt.Connect.Store.Save(c, secret); err != nil {
		return err
	}
	return rt.applyConnection(ctx, c, secret)
}

func (rt *Runtime) setProfile(name string) error {
	if _, err := rt.Models.Get(name); err != nil {
		return err
	}
	if a, err := rt.Agents.Get("default"); err == nil {
		a.Model = name
		rt.Agents.Register(a)
	}
	return nil
}

func (rt *Runtime) ConnectionStatus() connect.Status {
	if rt.Connect == nil {
		return connect.Status{}
	}
	return rt.Connect.Status()
}
