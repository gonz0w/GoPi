package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectGoAndPickBrew(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Catalog{
		Managers: []Manager{
			{ID: "brew", Bin: "brew", OS: []string{"darwin"}, Prefer: 5},
			{ID: "go", Bin: "go", Files: []string{"go.mod"}, Prefer: 3},
		},
		Recipes: []Recipe{{
			ID:     "go",
			Detect: Detect{Files: []string{"go.mod"}},
			Tools:  []Tool{{Bin: "definitely-missing-bin-xyz", Why: "test", Install: map[string]string{"go": "go install x@latest", "brew": "brew install x"}}},
		}},
	}
	items := c.Scan(dir)
	if len(items) != 1 || items[0].Have {
		t.Fatalf("%+v", items)
	}
	if items[0].Command == "" {
		t.Fatal("no install command")
	}
}
