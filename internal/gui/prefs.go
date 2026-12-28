package gui

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

func preferences() (string, map[string]any, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(home, ".forge", "ui.yaml")
	doc := map[string]any{}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return path, doc, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", nil, errors.New("invalid UI preferences")
	}
	raw, err := os.ReadFile(path)
	if err != nil || yaml.Unmarshal(raw, &doc) != nil || doc == nil {
		return "", nil, errors.New("unreadable UI preferences")
	}
	return path, doc, nil
}

func loadPanels() panelPrefs {
	_, doc, err := preferences()
	if err != nil {
		return panelPrefs{}
	}
	ui, _ := doc["ui"].(map[string]any)
	raw, err := yaml.Marshal(ui["panels"])
	var p panelPrefs
	if err != nil || yaml.Unmarshal(raw, &p) != nil {
		return panelPrefs{}
	}
	p.SessionWidth = max(0, min(4096, p.SessionWidth))
	p.InspectorWidth = max(0, min(4096, p.InspectorWidth))
	return p
}

func saveUIPref(themeID, layoutID string) {
	if err := updatePreferences(func(ui map[string]any) {
		if themeID != "" {
			ui["theme"] = themeID
		}
		if layoutID != "" {
			ui["layout"] = layoutID
		}
	}); err != nil {
		slog.Warn("Could not save UI preferences")
	}
}

func (a *App) savePanels() {
	if err := updatePreferences(func(ui map[string]any) { ui["panels"] = a.panels }); err != nil {
		a.announceWarning("Panel choices apply only to this session")
	}
}

func updatePreferences(change func(map[string]any)) error {
	path, doc, err := preferences()
	if err != nil {
		return err
	}
	ui, ok := doc["ui"].(map[string]any)
	if !ok {
		if _, exists := doc["ui"]; exists {
			return errors.New("invalid UI section")
		}
		ui = map[string]any{}
		doc["ui"] = ui
	}
	change(ui)
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ui-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("cannot write UI preferences")
	}
	return os.Rename(f.Name(), path)
}
