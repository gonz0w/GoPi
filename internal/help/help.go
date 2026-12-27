package help

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed bundled/*.yaml
var bundled embed.FS

type Topic struct {
	ID      string `yaml:"id"`
	Title   string `yaml:"title"`
	Summary string `yaml:"summary"`
	Body    string `yaml:"body"`
}

type Catalog struct {
	topics map[string]Topic
	order  []string
}

func Load(dirs ...string) (*Catalog, error) {
	c := &Catalog{topics: map[string]Topic{}}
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
			continue
		}
		c.add(raw)
	}
	for _, dir := range dirs {
		_ = c.loadDir(dir)
	}
	return c, nil
}

func DefaultDirs(workspace string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".forge", "help"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, "help"), filepath.Join(workspace, ".forge", "help"))
	}
	return dirs
}

func (c *Catalog) add(raw []byte) {
	var t Topic
	if yaml.Unmarshal(raw, &t) != nil || t.ID == "" {
		return
	}
	if _, ok := c.topics[t.ID]; !ok {
		c.order = append(c.order, t.ID)
	}
	c.topics[t.ID] = t
}

func (c *Catalog) loadDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !(strings.HasSuffix(e.Name(), ".yaml") || strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		c.add(raw)
	}
	return nil
}

func (c *Catalog) Get(id string) (Topic, bool) {
	if c == nil {
		return Topic{}, false
	}
	t, ok := c.topics[strings.ToLower(strings.TrimSpace(id))]
	return t, ok
}

func (c *Catalog) List() []Topic {
	if c == nil {
		return nil
	}
	out := make([]Topic, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.topics[id])
	}
	if len(out) == 0 {
		for _, t := range c.topics {
			out = append(out, t)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	}
	return out
}

func (c *Catalog) MergeTopic(t Topic) {
	if t.ID == "" {
		return
	}
	c.add(mustYAML(t))
}

func mustYAML(t Topic) []byte {
	b, _ := yaml.Marshal(t)
	return b
}
