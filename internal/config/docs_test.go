package config

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDocumentedSchemasAreValidYAML(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "docs", "schemas", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no documented schemas found")
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var node yaml.Node
		if err := yaml.Unmarshal(raw, &node); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestExampleConfigLoads(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OPENAI_API_KEY", "test-key")
	path := filepath.Join("..", "..", "config", "example.yaml")
	cfg, err := Load(LoadOptions{ConfigPath: path, Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != 1 || len(cfg.Diagnostics) != 0 {
		t.Fatalf("example config version=%d diagnostics=%v", cfg.Version, cfg.Diagnostics)
	}
}
