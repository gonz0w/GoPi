package uilayout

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
	layouts     map[string]Layout
	diagnostics []Diagnostic
}

func Load(dirs ...string) (*Catalog, error) {
	c := &Catalog{layouts: map[string]Layout{}}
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
		dirs = append(dirs, filepath.Join(home, ".forge", "layouts"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, "layouts"), filepath.Join(workspace, ".forge", "layouts"))
	}
	return dirs
}

func (c *Catalog) Get(id string) (Layout, error) {
	if id == "" {
		id = "codex"
	}
	l, ok := c.layouts[id]
	if !ok {
		if l, ok = c.layouts["codex"]; ok {
			return l, nil
		}
		return Layout{}, ferr.Config("layout", "unknown layout "+id)
	}
	return l, nil
}

func (c *Catalog) List() []Layout {
	out := make([]Layout, 0, len(c.layouts))
	for _, l := range c.layouts {
		out = append(out, l)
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
		if l, diagnostics := decode(raw, source); len(diagnostics) > 0 {
			c.diagnostics = append(c.diagnostics, diagnostics...)
		} else {
			c.layouts[l.ID] = l
		}
	}
}

func (c *Catalog) add(raw []byte, source string) error {
	l, diagnostics := decode(raw, source)
	if len(diagnostics) > 0 {
		return ferr.Config("layout", diagnosticsError("layout", diagnostics).Error())
	}
	c.layouts[l.ID] = l
	return nil
}

func decode(raw []byte, source string) (Layout, []Diagnostic) {
	l := Layout{
		Conversation: DefaultConversationOptions(),
		Responsive:   DefaultResponsiveOptions(),
		Sidebar:      DefaultSidebarOptions(),
	}
	if err := yaml.Unmarshal(raw, &l); err != nil {
		return Layout{}, []Diagnostic{{Source: source, Message: err.Error()}}
	}
	diagnostics := l.Validate(source)
	if len(diagnostics) > 0 {
		return Layout{}, diagnostics
	}
	if l.Name == "" {
		l.Name = l.ID
	}
	return l, nil
}
