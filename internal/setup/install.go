package setup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/execution"
	"gopkg.in/yaml.v3"
)

func Install(ctx context.Context, runner execution.Runner, ws, command string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", nil
	}
	if runner == nil {
		return "", fmt.Errorf("setup runner not set")
	}
	res, err := runner.Run(ctx, execution.Shell(command), execution.Options{
		WorkDir:        ws,
		MaxOutputBytes: 1 << 20,
	})
	s := strings.TrimSpace(strings.TrimSpace(res.Stdout) + "\n" + strings.TrimSpace(res.Stderr))
	if len(s) > 2000 {
		s = s[len(s)-2000:]
	}
	if err == nil && res.ExitCode != 0 {
		err = fmt.Errorf("setup command exited with code %d", res.ExitCode)
	}
	return s, err
}

func EnableIntel(ws string, intel map[string]any) error {
	if len(intel) == 0 {
		return nil
	}
	path := filepath.Join(ws, ".forge", "codeintel.yaml")
	cur := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := yaml.Unmarshal(raw, &cur); err != nil {
			return err
		}
	}
	langs, _ := cur["languages"].(map[string]any)
	if langs == nil {
		langs = map[string]any{}
	}
	for k, v := range intel {
		if _, exists := langs[k]; !exists {
			langs[k] = v
		}
	}
	cur["languages"] = langs
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := yaml.Marshal(cur)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
