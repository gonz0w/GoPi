package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/codeintel"
	"forge/internal/execution"
	"gopkg.in/yaml.v3"
)

const (
	OnAfterWrite = "after_write"
	OnAfterProve = "after_prove"
	OnBeforeDo   = "before_do"
)

const (
	RunFormat     = "format"
	RunDiagnose   = "diagnose"
	RunDirtyCheck = "dirty_check"
	RunSecrets    = "secrets"
)

type Hook struct {
	On    string `yaml:"on"`
	Match string `yaml:"match"`
	Run   string `yaml:"run"`
}

type Config struct {
	Hooks []Hook `yaml:"hooks"`
}

type Catalog struct {
	hooks     []Hook
	intel     *codeintel.Catalog
	workspace string
	runner    execution.Runner
}

func Load(workspace string, intel *codeintel.Catalog) *Catalog {
	return LoadWithRunner(workspace, intel, execution.NewHost(workspace))
}

func LoadWithRunner(workspace string, intel *codeintel.Catalog, runner execution.Runner) *Catalog {
	if runner == nil {
		runner = execution.NewHost(workspace)
	}
	c := &Catalog{
		intel:     intel,
		workspace: workspace,
		runner:    runner,
		hooks: []Hook{
			{On: OnAfterWrite, Match: "**/*", Run: RunFormat},
			{On: OnAfterProve, Run: RunDiagnose},
			{On: OnBeforeDo, Run: RunDirtyCheck},
		},
	}
	if home, err := os.UserHomeDir(); err == nil {
		c.mergeFile(filepath.Join(home, ".forge", "hooks.yaml"))
	}
	if workspace != "" {
		c.mergeFile(filepath.Join(workspace, ".forge", "hooks.yaml"))
	}
	return c
}

func (c *Catalog) mergeFile(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cfg Config
	if yaml.Unmarshal(raw, &cfg) != nil {
		return
	}
	if len(cfg.Hooks) == 0 {
		return
	}
	c.hooks = cfg.Hooks
}

func (c *Catalog) Run(ctx context.Context, on, path string) string {
	if c == nil {
		return ""
	}
	return c.RunWithRunner(ctx, c.runner, on, path)
}

func (c *Catalog) RunWithRunner(ctx context.Context, runner execution.Runner, on, path string) string {
	if c == nil {
		return ""
	}
	var parts []string
	for _, h := range c.hooks {
		if h.On != on {
			continue
		}
		if h.Match != "" && path != "" && !match(h.Match, path) {
			continue
		}
		if s := c.exec(ctx, runner, h.Run, path); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

func (c *Catalog) exec(ctx context.Context, runner execution.Runner, name, path string) string {
	switch name {
	case RunFormat:
		if c.intel == nil || path == "" {
			return ""
		}
		msg, err := c.intel.FormatWithRunner(ctx, runner, path)
		if err != nil {
			return "format: " + err.Error()
		}
		return msg
	case RunDiagnose:
		if c.intel == nil {
			return ""
		}
		out, code, err := c.intel.DiagnoseWithRunner(ctx, runner, path)
		if err != nil {
			if strings.TrimSpace(out) != "" {
				return "diagnose:\n" + out
			}
			return "diagnose: " + err.Error()
		}
		if strings.TrimSpace(out) == "" {
			if code == 0 {
				return "diagnose: ok"
			}
			return "diagnose: exit " + strconv.Itoa(code)
		}
		if code != 0 {
			return "diagnose:\n" + out
		}
		return "diagnose: ok"
	case RunDirtyCheck:
		return dirty(ctx, runner, c.workspace)
	case RunSecrets:
		if path == "" {
			return ""
		}
		return scanSecrets(filepath.Join(c.workspace, path))
	default:
		return ""
	}
}

func dirty(ctx context.Context, runner execution.Runner, ws string) string {
	if runner == nil {
		return "git: runner is not configured"
	}
	res, err := runner.Run(ctx, []string{"git", "status", "--porcelain"}, execution.Options{
		WorkDir: ws, MaxOutputBytes: 1 << 20,
	})
	if err != nil {
		return "git: " + err.Error()
	}
	if res.ExitCode != 0 {
		return "git: exit " + strconv.Itoa(res.ExitCode)
	}
	n := 0
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	if n == 0 {
		return "git: clean"
	}
	return "git: " + strconv.Itoa(n) + " dirty paths"
}

func scanSecrets(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := string(raw)
	for _, n := range []string{"AKIA", "-----BEGIN", "xai-", "sk-"} {
		if strings.Contains(s, n) {
			return "secrets: possible secret in " + filepath.Base(path)
		}
	}
	return ""
}

func match(pat, path string) bool {
	path = filepath.ToSlash(path)
	pat = filepath.ToSlash(pat)
	if pat == "**/*" || pat == "*" {
		return true
	}
	ok, err := filepath.Match(filepath.Base(pat), filepath.Base(path))
	return err == nil && ok
}
