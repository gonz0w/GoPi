package connect

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forge/internal/config"
	"forge/internal/ferr"
	"gopkg.in/yaml.v3"
)

//go:embed bundled/*.yaml
var bundled embed.FS

type Catalog struct {
	specs map[string]Spec
}

func LoadCatalog(dirs ...string) (*Catalog, error) {
	c := &Catalog{specs: map[string]Spec{}}
	entries, err := fs.ReadDir(bundled, "bundled")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		raw, err := bundled.ReadFile("bundled/" + e.Name())
		if err != nil {
			return nil, err
		}
		if err := c.add(raw); err != nil {
			return nil, err
		}
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if err := c.loadDir(dir, true, true); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func DefaultCatalogDirs(workspace string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".forge", "providers"))
	}
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, "providers"), filepath.Join(workspace, ".forge", "providers"))
	}
	return dirs
}

func (c *Catalog) Get(id string) (Spec, error) {
	s, ok := c.specs[id]
	if !ok {
		return Spec{}, ferr.Config("provider", "unknown provider plugin "+id)
	}
	return s, nil
}

func (c *Catalog) List() []Spec {
	out := make([]Spec, 0, len(c.specs))
	for _, s := range c.specs {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (c *Catalog) loadDir(dir string, allowOverride, allowCommandAuth bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return ferr.Config("provider", filepath.Join(dir, e.Name())+": "+err.Error())
		}
		var spec Spec
		if err := decodeSpec(raw, &spec); err != nil {
			return ferr.Config("provider", filepath.Join(dir, e.Name())+": "+err.Error())
		}
		if !allowCommandAuth {
			for _, auth := range spec.Auth {
				if auth.Type == "command" {
					return ferr.Config("provider", fmt.Sprintf("workspace provider %q cannot use command auth", spec.ID))
				}
			}
		}
		if !allowOverride {
			if _, exists := c.specs[spec.ID]; exists {
				return ferr.Config("provider", fmt.Sprintf("workspace provider %q cannot override an existing provider", spec.ID))
			}
		}
		if err := c.addSpec(spec); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) add(raw []byte) error {
	var s Spec
	if err := decodeSpec(raw, &s); err != nil {
		return ferr.Config("provider", err.Error())
	}
	return c.addSpec(s)
}

func decodeSpec(raw []byte, s *Spec) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(s)
}

func (c *Catalog) addSpec(s Spec) error {
	if s.ID == "" {
		return ferr.Config("provider", "provider plugin missing id")
	}
	if s.Protocol == "" {
		s.Protocol = "openai"
	}
	if s.Name == "" {
		s.Name = s.ID
	}
	if s.BaseURL != "" {
		if err := config.ValidateEndpointURL(s.BaseURL, len(s.Headers) > 0); err != nil {
			return ferr.Config("provider", fmt.Sprintf("provider %q base_url: %v", s.ID, err))
		}
	}
	c.specs[s.ID] = s
	return nil
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}
