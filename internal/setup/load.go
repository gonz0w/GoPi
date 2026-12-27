package setup

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Catalog struct {
	Managers []Manager
	Recipes  []Recipe
}

func Load(dirs ...string) *Catalog {
	c := &Catalog{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		c.mergeManagers(filepath.Join(dir, "managers.yaml"))
		c.mergeRecipes(filepath.Join(dir, "recipes"))
	}
	return c
}

func DefaultDirs(workspace string, packDirs []string) []string {
	var dirs []string
	dirs = append(dirs, packDirs...)
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".forge", "setup"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, ".forge", "setup"))
	}
	return dirs
}

func (c *Catalog) mergeManagers(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var f ManagersFile
	if yaml.Unmarshal(raw, &f) != nil {
		return
	}
	c.Managers = append(c.Managers, f.Managers...)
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
