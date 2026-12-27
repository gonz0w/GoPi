package gui

import (
	"log/slog"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

func saveUIPref(themeID, layoutID string) {
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("resolve UI preference directory", "error", err)
		return
	}
	dir := filepath.Join(home, ".forge")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		slog.Warn("create UI preference directory", "error", err)
		return
	}
	ui := map[string]string{}
	if themeID != "" {
		ui["theme"] = themeID
	}
	if layoutID != "" {
		ui["layout"] = layoutID
	}
	raw, err := yaml.Marshal(map[string]any{"ui": ui})
	if err != nil {
		slog.Warn("encode UI preferences", "error", err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "ui.yaml"), raw, 0o600); err != nil {
		slog.Warn("save UI preferences", "error", err)
	}
}
