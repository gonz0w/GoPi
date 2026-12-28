package codeintel

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"forge/internal/execution"
)

var diagLine = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?:[[:space:]]*(.+)$`)

const subprocessMaxOutputBytes = 1 << 20

func (c *Catalog) Diagnose(ctx context.Context, path string) (string, int, error) {
	return c.DiagnoseWithRunner(ctx, c.runner, path)
}

func (c *Catalog) DiagnoseWithRunner(ctx context.Context, runner execution.Runner, path string) (string, int, error) {
	if path == "" {
		return "no diagnose command — set diagnose: in .forge/codeintel.yaml", 0, nil
	}
	_, lang, ok := c.LangFor(path)
	if !ok || len(lang.Diagnose) == 0 {
		return "no diagnose command — set diagnose: in .forge/codeintel.yaml", 0, nil
	}
	if runner == nil {
		return "", 1, fmt.Errorf("diagnose runner is not configured")
	}
	opts := execution.Options{WorkDir: c.workspace, MaxOutputBytes: subprocessMaxOutputBytes}
	if lang.Diagnose[0] == "go" {
		opts.Env = map[string]string{"GOPROXY": "off", "GONOPROXY": "none", "GOTOOLCHAIN": "local", "GOENV": "off", "GOFLAGS": ""}
	}
	res, err := runner.Run(ctx, append([]string(nil), lang.Diagnose...), opts)
	code := res.ExitCode
	if err != nil && code == 0 {
		code = 1
	}
	return compactDiag(combinedOutput(res)), code, err
}

func compactDiag(s string) string {
	var hits []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if diagLine.MatchString(line) {
			hits = append(hits, line)
		}
	}
	if len(hits) == 0 {
		s = strings.TrimSpace(s)
		if len(s) > 2000 {
			s = s[len(s)-2000:]
		}
		return s
	}
	if len(hits) > 20 {
		hits = hits[len(hits)-20:]
	}
	return strings.Join(hits, "\n")
}

func (c *Catalog) Format(ctx context.Context, path string) (string, error) {
	return c.FormatWithRunner(ctx, c.runner, path)
}

func (c *Catalog) FormatWithRunner(ctx context.Context, runner execution.Runner, path string) (string, error) {
	_, lang, ok := c.LangFor(path)
	if !ok || len(lang.Format) == 0 {
		return "no formatter — set format: in .forge/codeintel.yaml", nil
	}
	if runner == nil {
		return "", fmt.Errorf("format runner is not configured")
	}
	command := append([]string(nil), lang.Format...)
	command = append(command, c.commandPath(path))
	res, err := runner.Run(ctx, command, execution.Options{
		WorkDir: c.workspace, MaxOutputBytes: subprocessMaxOutputBytes,
	})
	out := strings.TrimSpace(combinedOutput(res))
	if err != nil {
		return out, err
	}
	if res.ExitCode != 0 {
		if out == "" {
			out = "formatter exited with code " + strconv.Itoa(res.ExitCode)
		}
		return out, fmt.Errorf("formatter exited with code %d", res.ExitCode)
	}
	return "formatted " + path, nil
}

func combinedOutput(res execution.Result) string {
	switch {
	case res.Stdout == "":
		return res.Stderr
	case res.Stderr == "":
		return res.Stdout
	default:
		return res.Stdout + "\n" + res.Stderr
	}
}
