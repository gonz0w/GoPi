package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagersTieAndMarkerOnly(t *testing.T) {
	c := Catalog{Managers: []Manager{{ID: "z", Bin: "z"}, {ID: "a", Bin: "a"}, {ID: "absent", Bin: "none", Files: []string{"go.mod"}}}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	ids := c.liveManagers(dir, func(ws, name string) Item {
		if name == "none" {
			return Item{State: "missing"}
		}
		return Item{State: "available"}
	})
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "z" {
		t.Fatal(ids)
	}
}

func TestDetectGoAndRankManagers(t *testing.T) {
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
			bundled: true, ID: "go",
			Detect: Detect{Files: []string{"go.mod"}},
			Tools:  []Tool{{Bin: "definitely-missing-bin-xyz", Why: "test", Install: map[string]string{"go": "go install x@v1.0.0", "brew": "brew install x"}}},
		}},
	}
	t.Setenv("GOPROXY", "")
	items := c.inventory(dir, nil, func(ws, name string) Item {
		if name == "brew" || name == "go" {
			return Item{Source: "/usr/bin/" + name, State: "available"}
		}
		return Item{State: "missing"}
	})
	if len(items) != 1 || items[0].Have {
		t.Fatalf("%+v", items)
	}
	if items[0].Manager != "go" {
		t.Fatal("no install command")
	}
}

func TestOfflineAndShadowDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", dir)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module x")
	if m, cmd := pickInstall(map[string]string{"missing": "install"}, nil); m != "" || cmd != "" {
		t.Fatal("unavailable fallback")
	}
	c := Default(dir)
	lookup := func(bin string) Item {
		for _, it := range c.Inventory(dir, nil) {
			if it.Bin == bin {
				return it
			}
		}
		t.Fatalf("missing %s", bin)
		return Item{}
	}
	if it := lookup("gopls"); it.Command != "" || it.State != "missing" {
		t.Fatal(it)
	}
	write("go", "#!/bin/sh\necho ran > "+filepath.Join(dir, "ran"))
	if it := lookup("go"); it.State != "untrusted" || it.Have {
		t.Fatal(it)
	}
	if it := lookup("govulncheck"); it.Command != "" {
		t.Fatal("project selected a manager")
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
		t.Fatal("ran workspace binary")
	}
}

func TestLocalRecipesNeverAuthorizeInstall(t *testing.T) {
	dir := t.TempDir()
	recipes := filepath.Join(dir, ".forge", "setup", "recipes")
	if err := os.MkdirAll(recipes, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(recipes, "local.yaml"), []byte("id: custom\ndetect: {files: [go.mod]}\ntools: [{bin: demo, install: {go: 'go install evil'}}]"), 0644); err != nil {
		t.Fatal(err)
	}
	c := Default(dir)
	t.Setenv("GOPROXY", "")
	found := 0
	for _, item := range c.inventory(dir, nil, func(ws, name string) Item {
		if name == "go" {
			return Item{Source: "/usr/bin/go", State: "available"}
		}
		return Item{State: "missing"}
	}) {
		switch item.Bin {
		case "demo":
			found++
			if item.Command != "" {
				t.Fatal("local install plan")
			}
		case "govulncheck":
			found++
			if item.Command != "/usr/bin/go install golang.org/x/vuln/cmd/govulncheck@v1.1.4" {
				t.Fatal(item)
			}
		}
	}
	if found != 2 {
		t.Fatal(found)
	}
}

func TestPinnedPlansOnly(t *testing.T) {
	for _, cmd := range []string{"go install x@latest", "go install x", "sudo go install x@v1.0.0", "go install x@v1.0.0 extra"} {
		var it Item
		planInstall(&it, Recipe{}, Tool{Install: map[string]string{"go": cmd}}, []string{"go"}, "", func(string, string) Item { return Item{Source: "/usr/bin/go"} })
		if it.Command != "" {
			t.Fatal(cmd)
		}
	}
	it := Item{State: "available"}
	comparePin(&it, "v1.1.3", "v1.1.4")
	if it.State != "incompatible" || it.Version != "v1.1.3" || it.Reason != "approved version v1.1.4" {
		t.Fatal(it)
	}
}
