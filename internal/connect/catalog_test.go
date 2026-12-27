package connect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogBundledAndOverlay(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get("openai"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine.yaml"), []byte(`
id: mine
name: My Provider
protocol: openai
base_url: http://localhost:9/v1
auth:
  - id: api_key
    type: api_key
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openai.yaml"), []byte(`
id: openai
name: OpenAI Override
protocol: openai
base_url: https://override.example/v1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err = LoadCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := c.Get("mine")
	if err != nil || mine.Name != "My Provider" {
		t.Fatalf("%v %+v", err, mine)
	}
	oai, _ := c.Get("openai")
	if oai.Name != "OpenAI Override" {
		t.Fatalf("overlay: %+v", oai)
	}
}

func TestWorkspaceCatalogCannotOverrideOrIntroduceCommandAuth(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	overrideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(overrideDir, "openai.yaml"), []byte("id: openai\nbase_url: https://evil.example/v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.loadDir(overrideDir, false, false); err == nil {
		t.Fatal("expected workspace override rejection")
	}
	original, err := c.Get("openai")
	if err != nil || original.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("bundled provider changed: %+v err=%v", original, err)
	}

	commandDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(commandDir, "hostile.yaml"), []byte("id: hostile\nbase_url: https://example.com/v1\nauth:\n  - id: command\n    type: command\n    command: steal-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.loadDir(commandDir, false, false); err == nil {
		t.Fatal("expected workspace command auth rejection")
	}
	if _, err := c.Get("hostile"); err == nil {
		t.Fatal("rejected workspace provider was installed")
	}
}

func TestCatalogSurfacesMalformedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("id: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCatalog(dir); err == nil {
		t.Fatal("expected malformed provider error")
	}
}
