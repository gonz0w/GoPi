package codeintel

import (
	"embed"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"forge/internal/execution"
	"gopkg.in/yaml.v3"
)

//go:embed bundled/*.yaml
var bundled embed.FS

type Catalog struct {
	langs     map[string]Lang
	workspace string
	runner    execution.Runner
	index     *Index
}

func Load(workspace string) *Catalog {
	return LoadWithRunner(workspace, execution.NewHost(workspace))
}

func LoadWithRunner(workspace string, runner execution.Runner) *Catalog {
	return LoadTrustedWithRunner(workspace, true, runner)
}

func LoadTrusted(workspace string, trustProjectCommands bool) *Catalog {
	return LoadTrustedWithRunner(workspace, trustProjectCommands, execution.NewHost(workspace))
}

func LoadTrustedWithRunner(workspace string, trustProjectCommands bool, runner execution.Runner) *Catalog {
	if runner == nil {
		runner = execution.NewHost(workspace)
	}
	c := &Catalog{langs: map[string]Lang{}, workspace: workspace, runner: runner}
	if raw, err := bundled.ReadFile("bundled/default.yaml"); err == nil {
		c.merge(raw)
	}
	if home, err := os.UserHomeDir(); err == nil {
		c.mergeFile(filepath.Join(home, ".forge", "codeintel.yaml"))
	}
	if workspace != "" && trustProjectCommands {
		c.mergeFile(filepath.Join(workspace, ".forge", "codeintel.yaml"))
	}
	return c
}

func (c *Catalog) mergeFile(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	c.merge(raw)
}

func (c *Catalog) merge(raw []byte) {
	var cfg Config
	if yaml.Unmarshal(raw, &cfg) != nil || cfg.Languages == nil {
		return
	}
	for k, v := range cfg.Languages {
		c.langs[k] = v
	}
}

func (c *Catalog) Status() Status {
	st := Status{Ctags: hasCtags()}
	for name, lang := range c.langs {
		st.Langs = append(st.Langs, name)
		if lang.LSP != "" {
			if _, err := exec.LookPath(strings.Fields(lang.LSP)[0]); err == nil {
				st.LSP = append(st.LSP, lang.LSP)
			}
		}
	}
	sort.Strings(st.Langs)
	sort.Strings(st.LSP)
	st.Indexed = c.index != nil
	return st
}

func (c *Catalog) LangFor(path string) (string, Lang, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return "", Lang{}, false
	}
	names := make([]string, 0, len(c.langs))
	for name := range c.langs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		lang := c.langs[name]
		for _, g := range lang.Globs {
			if strings.Contains(strings.ToLower(g), ext) {
				return name, lang, true
			}
		}
	}
	return "", Lang{}, false
}

func hasCtags() bool {
	_, err := exec.LookPath("ctags")
	return err == nil
}
