package specloop

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"sort"

	"forge/internal/ferr"
	"forge/internal/planning"
	"gopkg.in/yaml.v3"
)

// Catalog is the overlayed checks.yaml document after pack, home, and
// trust-gated project layers.
type Catalog struct {
	rows []catalogRow
}

// LoadOptions injects overlay paths so tests never call os.UserHomeDir.
type LoadOptions struct {
	PackDirs             []string
	Home                 string
	Workspace            string
	TrustProjectCommands bool
	Warn                 func(string, ...any)
}

type catalogFile struct {
	Checks *[]catalogRow `yaml:"checks"`
}

type catalogRow struct {
	ID    string   `yaml:"id"`
	Argv  []string `yaml:"argv"`
	Stage string   `yaml:"stage"`
	Hosts []string `yaml:"hosts"`
}

// Load overlays pack, home, and optionally trusted project checks.yaml files.
// Missing files skip. A present trusted file that cannot be decoded fails closed.
func Load(opts LoadOptions) (*Catalog, error) {
	c := &Catalog{}
	dirs := append([]string(nil), opts.PackDirs...)
	sort.Slice(dirs, func(i, j int) bool {
		return filepath.Base(dirs[i]) < filepath.Base(dirs[j])
	})
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if err := c.loadFile(filepath.Join(dir, "checks.yaml")); err != nil {
			return nil, err
		}
	}
	if opts.Home != "" {
		if err := c.loadFile(filepath.Join(opts.Home, ".forge", "checks.yaml")); err != nil {
			return nil, err
		}
	}
	if opts.Workspace != "" && opts.TrustProjectCommands {
		if err := c.loadFile(filepath.Join(opts.Workspace, ".forge", "checks.yaml")); err != nil {
			return nil, err
		}
	}
	if !opts.TrustProjectCommands && opts.Workspace != "" {
		path := filepath.Join(opts.Workspace, ".forge", "checks.yaml")
		if _, err := os.Stat(path); err == nil {
			warn := opts.Warn
			if warn == nil {
				warn = slog.Warn
			}
			warn("checks catalog ignored", "path", path, "reason", "security.trust_project_commands is off")
		}
	}
	return c, nil
}

func (c *Catalog) loadFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return ferr.Config("read", path+": "+err.Error())
	}
	var file catalogFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		return ferr.Config("parse", path+": "+err.Error())
	}
	if file.Checks == nil {
		return ferr.Config("validation", path+": missing checks key")
	}
	if err := validateLayer(path, *file.Checks); err != nil {
		return err
	}
	c.overlay(*file.Checks)
	return nil
}

func validateLayer(path string, rows []catalogRow) error {
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.ID == "" {
			return ferr.Config("validation", path+": missing id")
		}
		if _, dup := seen[row.ID]; dup {
			return ferr.Config("validation", path+": duplicate id")
		}
		seen[row.ID] = struct{}{}
		if len(row.Argv) < 1 {
			return ferr.Config("validation", path+": empty argv")
		}
		for _, tok := range row.Argv {
			if tok == "" {
				return ferr.Config("validation", path+": empty argv")
			}
		}
		for _, tok := range row.Hosts {
			if tok == "" {
				return ferr.Config("validation", path+": empty host")
			}
		}
		switch row.Stage {
		case "produce", "verify", "both":
		case "":
			return ferr.Config("validation", path+": missing stage")
		default:
			return ferr.Config("validation", path+": unknown stage")
		}
	}
	return nil
}

func (c *Catalog) overlay(rows []catalogRow) {
	for _, row := range rows {
		stored := catalogRow{
			ID:    row.ID,
			Argv:  append([]string(nil), row.Argv...),
			Stage: row.Stage,
			Hosts: append([]string(nil), row.Hosts...),
		}
		replaced := false
		for i, existing := range c.rows {
			if existing.ID == stored.ID {
				c.rows[i] = stored
				replaced = true
				break
			}
		}
		if !replaced {
			c.rows = append(c.rows, stored)
		}
	}
}

// ForStage returns checks whose stage is the requested produce/verify stage or both.
func (c *Catalog) ForStage(stage string) []planning.PlannedCheck {
	if c == nil {
		return nil
	}
	if stage != "produce" && stage != "verify" {
		return nil
	}
	var out []planning.PlannedCheck
	for _, row := range c.rows {
		if row.Stage == stage || row.Stage == "both" {
			out = append(out, planning.PlannedCheck{Name: row.ID, Command: append([]string(nil), row.Argv...), Hosts: append([]string(nil), row.Hosts...)})
		}
	}
	return out
}

// Union merges catalog produce rows with task checks. Catalog order is preserved;
// a task row with the same Name replaces the catalog row in place; task-only names append.
func Union(catalog, task []planning.PlannedCheck) []planning.PlannedCheck {
	out := make([]planning.PlannedCheck, 0, len(catalog)+len(task))
	index := make(map[string]int, len(catalog)+len(task))
	for _, row := range catalog {
		cmd := append([]string(nil), row.Command...)
		hosts := append([]string(nil), row.Hosts...)
		index[row.Name] = len(out)
		out = append(out, planning.PlannedCheck{Name: row.Name, Command: cmd, Hosts: hosts})
	}
	for _, row := range task {
		cmd := append([]string(nil), row.Command...)
		hosts := append([]string(nil), row.Hosts...)
		if i, ok := index[row.Name]; ok {
			out[i] = planning.PlannedCheck{Name: row.Name, Command: cmd, Hosts: hosts}
			continue
		}
		index[row.Name] = len(out)
		out = append(out, planning.PlannedCheck{Name: row.Name, Command: cmd, Hosts: hosts})
	}
	return out
}
