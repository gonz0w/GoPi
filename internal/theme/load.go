package theme

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forge/internal/ferr"
	"gopkg.in/yaml.v3"
)

//go:embed bundled/*.yaml
var bundled embed.FS

type Catalog struct {
	themes      map[string]Theme
	diagnostics []Diagnostic
}

func Load(dirs ...string) (*Catalog, error) {
	c := &Catalog{themes: map[string]Theme{}}
	entries, err := fs.ReadDir(bundled, "bundled")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		raw, err := bundled.ReadFile("bundled/" + e.Name())
		if err != nil {
			return nil, err
		}
		if err := c.add(raw, "bundled/"+e.Name()); err != nil {
			return nil, err
		}
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		c.loadDir(dir)
	}
	return c, nil
}

func DefaultDirs(workspace string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".forge", "themes"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, "themes"), filepath.Join(workspace, ".forge", "themes"))
	}
	return dirs
}

func (c *Catalog) Get(id string) (Theme, error) {
	if id == "" {
		id = "default"
	}
	t, ok := c.themes[id]
	if !ok {
		if t, ok = c.themes["default"]; ok {
			return t, nil
		}
		return Theme{}, ferr.Config("theme", "unknown theme "+id)
	}
	return t, nil
}

func (c *Catalog) List() []Theme {
	out := make([]Theme, 0, len(c.themes))
	for _, t := range c.themes {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (c *Catalog) Diagnostics() []Diagnostic {
	return append([]Diagnostic(nil), c.diagnostics...)
}

func (c *Catalog) loadDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			c.diagnostics = append(c.diagnostics, Diagnostic{Source: dir, Message: err.Error()})
		}
		return
	}
	for _, e := range entries {
		if e.IsDir() || !(strings.HasSuffix(e.Name(), ".yaml") || strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		source := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(source)
		if err != nil {
			c.diagnostics = append(c.diagnostics, Diagnostic{Source: source, Message: err.Error()})
			continue
		}
		if t, diagnostics := decode(raw, source); len(diagnostics) > 0 {
			c.diagnostics = append(c.diagnostics, diagnostics...)
		} else {
			c.themes[t.ID] = t
		}
	}
}

func (c *Catalog) add(raw []byte, source string) error {
	t, diagnostics := decode(raw, source)
	if len(diagnostics) > 0 {
		return ferr.Config("theme", diagnosticsError("theme", diagnostics).Error())
	}
	c.themes[t.ID] = t
	return nil
}

func decode(raw []byte, source string) (Theme, []Diagnostic) {
	var t Theme
	if err := yaml.Unmarshal(raw, &t); err != nil {
		return Theme{}, []Diagnostic{{Source: source, Message: err.Error()}}
	}
	diagnostics := t.Validate(source)
	if len(diagnostics) > 0 {
		return Theme{}, diagnostics
	}
	if t.Name == "" {
		t.Name = t.ID
	}
	return t, nil
}
