package setup

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (c *Catalog) Scan(workspace string) []Item {
	text := gatherText(workspace)
	var stacks []Recipe
	for _, r := range c.Recipes {
		if matchRecipe(workspace, text, r.Detect) {
			stacks = append(stacks, r)
		}
	}
	mgrs := c.liveManagers(workspace)
	var out []Item
	for _, r := range stacks {
		for _, t := range r.Tools {
			it := Item{Stack: r.ID, Bin: t.Bin, Why: t.Why, Intel: r.Intel}
			if _, err := exec.LookPath(t.Bin); err == nil {
				it.Have = true
			}
			it.Manager, it.Command = pickInstall(t.Install, mgrs)
			out = append(out, it)
		}
	}
	return out
}

func gatherText(ws string) string {
	var b strings.Builder
	for _, name := range []string{"README.md", "README", "docs", "AGENTS.md"} {
		p := filepath.Join(ws, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			raw, _ := os.ReadFile(p)
			if len(raw) > 4000 {
				raw = raw[:4000]
			}
			b.Write(raw)
			b.WriteByte('\n')
		}
	}
	return strings.ToLower(b.String())
}

func matchRecipe(ws, text string, d Detect) bool {
	for _, f := range d.Files {
		if _, err := os.Stat(filepath.Join(ws, f)); err == nil {
			return true
		}
	}
	for _, g := range d.Globs {
		ext := filepath.Ext(strings.TrimPrefix(g, "**/*"))
		if ext == "" {
			continue
		}
		found := false
		_ = filepath.WalkDir(ws, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if e.Name() == ".git" || e.Name() == "node_modules" || e.Name() == ".forge" || e.Name() == "vendor" || e.Name() == "__pycache__" || e.Name() == ".venv" || e.Name() == "venv" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(filepath.Ext(path), ext) {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if found {
			return true
		}
	}
	for _, k := range d.Keywords {
		if k != "" && strings.Contains(text, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

func (c *Catalog) liveManagers(ws string) []string {
	type scored struct {
		id    string
		score int
	}
	var live []scored
	goos := runtime.GOOS
	for _, m := range c.Managers {
		if len(m.OS) > 0 && !contains(m.OS, goos) {
			continue
		}
		ok := false
		if m.Bin != "" {
			if _, err := exec.LookPath(m.Bin); err == nil {
				ok = true
			}
		}
		for _, f := range m.Files {
			if _, err := os.Stat(filepath.Join(ws, f)); err == nil {
				ok = true
			}
		}
		if !ok && m.Bin == "" && len(m.Files) == 0 {
			ok = true
		}
		if !ok {
			continue
		}
		s := m.Prefer
		if contains(m.OS, goos) {
			s += 10
		}
		for _, f := range m.Files {
			if _, err := os.Stat(filepath.Join(ws, f)); err == nil {
				s += 20
			}
		}
		live = append(live, scored{m.ID, s})
	}
	for i := 0; i < len(live); i++ {
		for j := i + 1; j < len(live); j++ {
			if live[j].score > live[i].score {
				live[i], live[j] = live[j], live[i]
			}
		}
	}
	var ids []string
	for _, s := range live {
		ids = append(ids, s.id)
	}
	return ids
}

func pickInstall(install map[string]string, mgrs []string) (string, string) {
	for _, id := range mgrs {
		if cmd, ok := install[id]; ok && cmd != "" {
			return id, cmd
		}
	}
	for k, cmd := range install {
		if cmd != "" {
			return k, cmd
		}
	}
	return "", ""
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
