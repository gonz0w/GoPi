package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"forge/internal/execution"
	"gopkg.in/yaml.v3"
)

// Install re-derives the plan from the embedded catalog after approval.
func Install(ctx context.Context, runner execution.Runner, ws string, chosen Item, approved bool) error {
	return install(ctx, runner, ws, chosen, approved, Default, inspect, EnableIntel)
}

func install(ctx context.Context, runner execution.Runner, ws string, chosen Item, approved bool, catalog func(string) *Catalog, probe lookup, configure func(string, map[string]any) error) error {
	if !approved || runner == nil || len(chosen.argv) == 0 {
		return errors.New("no approved install plan")
	}
	var current Item
	for _, it := range catalog(ws).inventory(ws, nil, probe) {
		if it.Bin == chosen.Bin && it.Stack == chosen.Stack && it.Command == chosen.Command && slices.Equal(it.argv, chosen.argv) {
			current = it
			break
		}
	}
	if len(current.argv) == 0 || ctx.Err() != nil {
		return errors.New("install plan unavailable or changed")
	}
	dir, err := os.MkdirTemp("", "forge-setup-")
	if err != nil {
		return errors.New("cannot prepare install directory")
	}
	defer os.RemoveAll(dir)
	if !external(ws, dir) {
		return errors.New("install directory must be outside the workspace")
	}
	opts := execution.Options{WorkDir: dir, MaxOutputBytes: 1 << 20, Env: map[string]string{
		"PATH": filepath.Dir(current.argv[0]) + ":/usr/bin:/bin", "GOWORK": "off", "GOENV": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "",
	}}
	res, err := runner.Run(ctx, current.argv, opts)
	if err != nil || res.ExitCode != 0 {
		return errors.New("tool install failed")
	}
	for _, it := range catalog(ws).inventory(ws, nil, probe) {
		if it.Stack == current.Stack && it.Bin == current.Bin && it.Have {
			if err := configure(ws, current.Intel); err != nil {
				return errors.New("tool verified but code intelligence configuration failed")
			}
			return nil
		}
	}
	return errors.New("install exited successfully but the approved tool is unavailable on PATH")
}

func EnableIntel(ws string, intel map[string]any) error {
	if len(intel) == 0 {
		return nil
	}
	dir := filepath.Join(ws, ".forge")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("invalid Forge directory")
	}
	path := filepath.Join(dir, "codeintel.yaml")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() || err != nil && !os.IsNotExist(err) {
		return errors.New("invalid code intelligence file")
	}
	cur := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := yaml.Unmarshal(raw, &cur); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if cur == nil {
		return errors.New("invalid code intelligence configuration")
	}
	langs, _ := cur["languages"].(map[string]any)
	if _, exists := cur["languages"]; exists && langs == nil {
		return errors.New("invalid language configuration")
	}
	if langs == nil {
		langs = map[string]any{}
	}
	changed := false
	for k, v := range intel {
		if _, exists := langs[k]; !exists {
			langs[k] = v
			changed = true
		}
	}
	if !changed {
		return nil
	}
	cur["languages"] = langs
	raw, err := yaml.Marshal(cur)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".intel-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("cannot save language configuration")
	}
	return os.Rename(f.Name(), path)
}
