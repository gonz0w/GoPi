package specloop

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"forge/internal/checkrun"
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
	Coverage yaml.Node `yaml:"coverage"`
	scope    *checkrun.CoverageScope
	ID       string    `yaml:"id"`
	Argv     []string  `yaml:"argv"`
	Stage    string    `yaml:"stage"`
	Class    yaml.Node `yaml:"class"`
	Hosts    []string  `yaml:"hosts"`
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

// Decode explicitly because YAML otherwise coerces booleans and numbers to paths.
func coverageScope(node yaml.Node) *checkrun.CoverageScope {
	if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
		return nil
	}
	scope := &checkrun.CoverageScope{}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		switch key.Value {
		case "task_id":
			if value.Kind != yaml.ScalarNode || value.ShortTag() != "!!str" || scope.TaskID != "" || value.Value == "" {
				return nil
			}
			scope.TaskID = value.Value
		case "files":
			if value.Kind != yaml.SequenceNode || value.ShortTag() != "!!seq" || len(value.Content) == 0 || len(scope.Files) != 0 {
				return nil
			}
			for _, file := range value.Content {
				if file.Kind != yaml.ScalarNode || file.ShortTag() != "!!str" {
					return nil
				}
				scope.Files = append(scope.Files, file.Value)
			}
		default:
			return nil
		}
	}
	return scope
}

func validateLayer(path string, rows []catalogRow) error {
	seen := make(map[string]struct{}, len(rows))
	for i := range rows {
		row := &rows[i]
		if !row.Coverage.IsZero() {
			if strings.TrimSpace(row.ID) != row.ID {
				return ferr.Config("validation", path+": coverage check id has surrounding whitespace")
			}
			row.scope = coverageScope(row.Coverage)
			if row.Stage != "produce" || !row.Class.IsZero() || !row.scope.Valid() {
				return ferr.Config("validation", path+": invalid coverage check")
			}
		}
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
		if !row.Class.IsZero() && (row.Class.ShortTag() != "!!str" || (row.Class.Value != "test" && row.Class.Value != "quality")) {
			return ferr.Config("validation", path+": unknown check class")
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
			scope: row.scope,
			ID:    row.ID,
			Argv:  append([]string(nil), row.Argv...),
			Stage: row.Stage,
			Class: row.Class,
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

// Union rejects conflicting task definitions, so an active catalog ID
// identifies the exact check that ran. Verify-only IDs cannot classify tasks.
func (c *Catalog) produceQualityIDs() map[string]bool {
	if c == nil {
		return nil
	}
	ids := make(map[string]bool)
	for _, row := range c.rows {
		if row.Class.Value == "quality" && (row.Stage == "produce" || row.Stage == "both") {
			ids[row.ID] = true
		}
	}
	return ids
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
			check := planning.PlannedCheck{Name: row.ID, Command: slices.Clone(row.Argv), Hosts: slices.Clone(row.Hosts)}
			if row.scope != nil {
				check.Coverage = &checkrun.CoverageScope{TaskID: row.scope.TaskID, Files: slices.Clone(row.scope.Files)}
			}
			out = append(out, check)
		}
	}
	return out
}

// Union preserves catalog order and rejects changes to an existing check.
func Union(catalog, task []planning.PlannedCheck) ([]planning.PlannedCheck, error) {
	return checkrun.Union(catalog, task)
}
