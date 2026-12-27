package gui

import (
	"context"
	"fmt"

	uilayout "forge/internal/layout"
	"forge/internal/theme"
	"forge/internal/uiyaml"
)

func (a *App) reloadUI() {
	workspace := a.rt.Cfg.Runtime.Workspace
	packDirs := []string{}
	if a.rt.Packs != nil {
		packDirs = a.rt.Packs.PackDirs()
	}
	currentTheme, currentLayout := a.theme.ID, a.lay.ID
	a.worker(func(context.Context) {
		themes, themeErr := theme.Load(theme.DefaultDirs(workspace)...)
		layouts, layoutErr := uilayout.Load(uilayout.DefaultDirs(workspace)...)
		bar := uiyaml.LoadStatusBar(uiyaml.StatusBarPaths(workspace, packDirs)...)
		diagnostics := len(bar.Diagnostics)
		if themes != nil {
			diagnostics += len(themes.Diagnostics())
		}
		if layouts != nil {
			diagnostics += len(layouts.Diagnostics())
		}
		a.post(func() {
			if themeErr != nil || layoutErr != nil {
				a.announceError(fmt.Sprintf("Reload UI: %v", firstError(themeErr, layoutErr)))
				return
			}
			a.themes = themes
			if next, ok := exactTheme(themes, currentTheme); ok {
				a.useTheme(next)
			}
			a.lays = layouts
			if next, ok := exactLayout(layouts, currentLayout); ok {
				a.useLayout(next)
			}
			if len(bar.Diagnostics) == 0 {
				a.bar = bar
			}
			if diagnostics > 0 {
				a.announceWarning(fmt.Sprintf("UI reloaded with %d diagnostics; previous invalid surfaces retained", diagnostics))
			} else {
				a.announceSuccess("UI reloaded")
			}
		})
	})
}

func exactTheme(catalog *theme.Catalog, id string) (theme.Theme, bool) {
	if catalog == nil {
		return theme.Theme{}, false
	}
	for _, candidate := range catalog.List() {
		if candidate.ID == id {
			return candidate, true
		}
	}
	return theme.Theme{}, false
}

func exactLayout(catalog *uilayout.Catalog, id string) (uilayout.Layout, bool) {
	if catalog == nil {
		return uilayout.Layout{}, false
	}
	for _, candidate := range catalog.List() {
		if candidate.ID == id {
			return candidate, true
		}
	}
	return uilayout.Layout{}, false
}

func firstError(errors ...error) error {
	for _, err := range errors {
		if err != nil {
			return err
		}
	}
	return nil
}
