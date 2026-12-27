package gui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"forge/internal/config"
	uilayout "forge/internal/layout"
	forgeruntime "forge/internal/runtime"
	"forge/internal/theme"
)

func TestReloadUIRetainsMissingActiveSurfaceAndRefreshesCatalogs(t *testing.T) {
	workspace := t.TempDir()
	themeDir := filepath.Join(workspace, "themes")
	layoutDir := filepath.Join(workspace, "layouts")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layoutDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themeDir, "fresh.yaml"), []byte("id: fresh\nname: Fresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layoutDir, "fresh.yaml"), []byte("id: fresh\nname: Fresh\nroot:\n  type: conversation\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults()
	cfg.Runtime.Workspace = workspace
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := &App{
		rt:        &forgeruntime.Runtime{Cfg: cfg},
		ctx:       ctx,
		cancelAll: cancel,
		jobs:      make(chan func(), 8),
		theme:     theme.Theme{ID: "removed-theme"},
		lay:       uilayout.Layout{ID: "removed-layout"},
	}

	a.reloadUI()
	a.workers.Wait()
	a.drain()

	if a.theme.ID != "removed-theme" || a.lay.ID != "removed-layout" {
		t.Fatalf("active surfaces changed: theme=%q layout=%q", a.theme.ID, a.lay.ID)
	}
	if _, ok := exactTheme(a.themes, "fresh"); !ok {
		t.Fatal("reloaded theme catalog does not contain fresh theme")
	}
	if _, ok := exactLayout(a.lays, "fresh"); !ok {
		t.Fatal("reloaded layout catalog does not contain fresh layout")
	}
	if a.notice.Text != "UI reloaded" || a.notice.Tone != noticeSuccess {
		t.Fatalf("reload notice=%+v", a.notice)
	}
}
