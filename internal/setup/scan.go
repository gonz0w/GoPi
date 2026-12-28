package setup

import (
	"cmp"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func gatherText(ws string) string {
	var b strings.Builder
	for _, name := range []string{"README.md", "README", "docs", "AGENTS.md"} {
		p := filepath.Join(ws, name)
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 4000))
			f.Close()
			b.Write(raw)
			b.WriteByte('\n')
		}
	}
	return strings.ToLower(b.String())
}

func matchRecipe(ws, text string, d Detect) bool {
	for _, f := range d.Files {
		if !fs.ValidPath(f) {
			continue
		}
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

func (c *Catalog) liveManagers(ws string, probe lookup) []string {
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
		if m.Bin == "" || probe(ws, m.Bin).State != "available" {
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
	slices.SortFunc(live, func(a, b scored) int {
		if a.score != b.score {
			return cmp.Compare(b.score, a.score)
		}
		return strings.Compare(a.id, b.id)
	})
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
