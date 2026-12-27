package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/execution"
)

type installRunner struct {
	ctx     context.Context
	command []string
	opts    execution.Options
	result  execution.Result
	err     error
}

func (r *installRunner) Run(ctx context.Context, command []string, opts execution.Options) (execution.Result, error) {
	r.ctx, r.command, r.opts = ctx, command, opts
	return r.result, r.err
}

func TestApprovedInstall(t *testing.T) {
	for _, mode := range []string{"refused", "offline", "absent", "shadow", "changed", "runner", "missing after", "configure", "success"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GOPROXY", "")
			runner := &installRunner{}
			if mode == "runner" {
				runner.result.ExitCode = 1
			}
			manager := "/usr/bin/go"
			if mode == "absent" {
				manager = ""
			}
			if mode == "shadow" {
				manager = filepath.Join(dir, "go")
			}
			find := func(ws, bin string) Item {
				if bin == "go" && manager != "" {
					return Item{Source: manager, State: "available"}
				}
				if bin == "gopls" && runner.command != nil && mode != "missing after" {
					return Item{Source: "/usr/bin/gopls", State: "available"}
				}
				return Item{State: "missing"}
			}
			// Use a synthetic non-Go stack to keep post-install identity checks independent of host binaries.
			catalog := func(string) *Catalog {
				return &Catalog{Managers: []Manager{{ID: "go", Bin: "go"}}, Recipes: []Recipe{{ID: "fixture", bundled: true, Detect: Detect{Files: []string{"marker"}}, Tools: []Tool{{Bin: "gopls", Install: map[string]string{"go": "go install golang.org/x/tools/gopls@v0.21.1"}}}}}}
			}
			if err := os.WriteFile(filepath.Join(dir, "marker"), nil, 0644); err != nil {
				t.Fatal(err)
			}
			plan := catalog(dir).inventory(dir, nil, find)[0]
			if runner.command != nil {
				t.Fatal("discovery ran a command")
			}
			if mode == "offline" {
				t.Setenv("GOPROXY", "off")
			}
			if mode == "changed" {
				manager = "/opt/bin/go"
			}
			configured := false
			err := install(t.Context(), runner, dir, plan, mode != "refused", catalog, find, func(string, map[string]any) error {
				configured = true
				if mode == "configure" {
					return errors.New("private configuration error")
				}
				return nil
			})
			if (err == nil) != (mode == "success") {
				t.Fatalf("result %v", err)
			}
			if configured != (mode == "configure" || mode == "success") {
				t.Fatal("configuration stage")
			}
			if mode == "configure" && !strings.Contains(err.Error(), "configuration failed") {
				t.Fatal(err)
			}
			switch mode {
			case "refused", "offline", "absent", "shadow", "changed":
				if runner.command != nil {
					t.Fatal("unexpected execution")
				}
			default:
				if strings.Join(runner.command, " ") != "/usr/bin/go install golang.org/x/tools/gopls@v0.21.1" || runner.opts.WorkDir == dir || runner.opts.Env["GOWORK"] != "off" || runner.opts.Env["GOTOOLCHAIN"] != "local" {
					t.Fatal("unexpected execution options")
				}
			}
		})
	}
}

func TestEnableIntelSafety(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, ".forge")); err != nil {
		t.Fatal(err)
	}
	if EnableIntel(dir, map[string]any{"go": "test"}) == nil {
		t.Fatal("followed link")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("wrote outside workspace")
	}
}
