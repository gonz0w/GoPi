package theme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundledAndOverlay(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	th, err := c.Get("default")
	if err != nil || th.Assistant.Prefix != "Forge" {
		t.Fatalf("%v %+v", err, th)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine.yaml"), []byte(`
id: mine
name: Mine
assistant:
  prefix: Bot
  fg: "#00ff00"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := c.Get("mine")
	if err != nil || mine.Assistant.Prefix != "Bot" {
		t.Fatalf("%v %+v", err, mine)
	}
}

func TestMalformedCustomThemeKeepsBundledDefaultAndReportsSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "default.yaml")
	if err := os.WriteFile(path, []byte(`
id: default
motion:
  mode: frantic
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Get("default")
	if err != nil {
		t.Fatal(err)
	}
	if got.Assistant.Prefix != "Forge" || got.Semantic.Surfaces.Base == "" {
		t.Fatalf("bundled default was not retained: %+v", got)
	}
	diagnostics := c.Diagnostics()
	if len(diagnostics) != 1 || diagnostics[0].Source != path || diagnostics[0].Path != "motion.mode" {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	if !strings.Contains(diagnostics[0].Error(), path) {
		t.Fatalf("diagnostic does not include source: %v", diagnostics[0])
	}
}

func TestThemeValidationIsSourceAware(t *testing.T) {
	diagnostics := Validate(Theme{
		ID: "bad",
		Semantic: SemanticTokens{
			Radii: RadiusTokens{Small: -1},
		},
		Motion: MotionTokens{FastMS: 200, NormalMS: 100},
	}, "custom/theme.yaml")
	if len(diagnostics) != 2 {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	for _, diagnostic := range diagnostics {
		if diagnostic.Source != "custom/theme.yaml" {
			t.Fatalf("missing source: %+v", diagnostic)
		}
	}
}

func TestMalformedThemeYAMLIsDiagnostic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(path, []byte("id: [broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := c.Diagnostics()
	if len(diagnostics) != 1 || diagnostics[0].Source != path {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	if _, err := c.Get("default"); err != nil {
		t.Fatal("bundled default unavailable after malformed YAML:", err)
	}
}
