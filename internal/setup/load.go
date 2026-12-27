package setup

import (
	"os"
	"path/filepath"
	"strings"

	"forge/packs/setup"
	"gopkg.in/yaml.v3"
)

type Catalog struct {
	Managers []Manager
	Recipes  []Recipe
}

func localDirs(workspace string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".forge", "setup"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, ".forge", "setup"))
	}
	return dirs
}

func (c *Catalog) mergeRecipes(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !(strings.HasSuffix(e.Name(), ".yaml") || strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var r Recipe
		if yaml.Unmarshal(raw, &r) != nil || r.ID == "" {
			continue
		}
		c.Recipes = append(c.Recipes, r)
	}
}

// Default reads installation authority only from the binary. Additional
// local recipes can describe tools but never select commands or managers.
func Default(ws string) *Catalog {
	var managers ManagersFile
	b, _ := setupbundle.Files.ReadFile("managers.yaml")
	if yaml.Unmarshal(b, &managers) != nil {
		return &Catalog{}
	}
	c := &Catalog{Managers: managers.Managers}
	known := map[string]bool{}
	entries, _ := setupbundle.Files.ReadDir("recipes")
	for _, entry := range entries {
		b, err := setupbundle.Files.ReadFile("recipes/" + entry.Name())
		var r Recipe
		if err != nil || yaml.Unmarshal(b, &r) != nil {
			continue
		}
		r.bundled = true
		known[r.ID] = true
		c.Recipes = append(c.Recipes, r)
	}
	var local Catalog
	for _, dir := range localDirs(ws) {
		local.mergeRecipes(filepath.Join(dir, "recipes"))
	}
	for _, r := range local.Recipes {
		if !known[r.ID] && safeName.MatchString(r.ID) {
			known[r.ID] = true
			c.Recipes = append(c.Recipes, r)
		}
	}
	return c
}
