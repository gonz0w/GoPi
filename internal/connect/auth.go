package connect

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"forge/internal/execution"
	"forge/internal/ferr"
)

func ResolveAuth(ctx context.Context, runner execution.Runner, spec AuthSpec, secret string) (token string, headers map[string]string, err error) {
	headers = copyHeaders(spec.Headers)
	switch spec.Type {
	case "", "api_key":
		token = strings.TrimSpace(secret)
		if token == "" && spec.Env != "" {
			token = os.Getenv(spec.Env)
		}
		if token == "" && spec.Optional {
			return "none", headers, nil
		}
		if token == "" {
			return "", nil, ferr.Config("auth", "missing api key")
		}
		return token, headers, nil
	case "env":
		if spec.Env == "" {
			return "", nil, ferr.Config("auth", "auth env not set")
		}
		token = os.Getenv(spec.Env)
		if token == "" {
			return "", nil, ferr.Config("auth", "environment variable "+spec.Env+" is empty")
		}
		return token, headers, nil
	case "file_token":
		token, err = readFileToken(expandHome(spec.Path), spec.JSONKey)
		if err != nil {
			return "", nil, err
		}
		return token, headers, nil
	case "command":
		if spec.Command == "" {
			return "", nil, ferr.Config("auth", "auth command not set")
		}
		if runner == nil {
			return "", nil, ferr.Config("auth", "auth command runner not set")
		}
		timeout := 30 * time.Second
		if spec.Timeout != "" {
			parsed, parseErr := time.ParseDuration(spec.Timeout)
			if parseErr != nil || parsed <= 0 {
				return "", nil, ferr.Config("auth", "invalid command timeout")
			}
			timeout = parsed
		}
		limit := spec.MaxOutputBytes
		if limit <= 0 {
			limit = 64 << 10
		}
		res, runErr := runner.Run(ctx, execution.Shell(spec.Command), execution.Options{
			Timeout:        timeout,
			MaxOutputBytes: limit,
		})
		if res.StdoutTruncated || res.StderrTruncated {
			return "", nil, ferr.Config("auth", "auth command output truncated")
		}
		if runErr != nil || res.ExitCode != 0 {
			msg := strings.TrimSpace(res.Stderr)
			if msg == "" {
				if runErr != nil {
					msg = runErr.Error()
				} else {
					msg = "auth command exited with code " + strconv.Itoa(res.ExitCode)
				}
			}
			return "", nil, ferr.Config("auth", msg)
		}
		token, err = parseTokenOutput([]byte(res.Stdout))
		if err != nil {
			return "", nil, err
		}
		return token, headers, nil
	default:
		return "", nil, ferr.Config("auth", "unknown auth type "+spec.Type)
	}
}

func NeedsSecret(spec AuthSpec) bool {
	if spec.Optional {
		return false
	}
	switch spec.Type {
	case "", "api_key":
		return spec.Env == "" || os.Getenv(spec.Env) == ""
	default:
		return false
	}
}

func expandHome(path string) string {
	if path == "" {
		return path
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

func readFileToken(path, jsonKey string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ferr.Config("auth", err.Error())
	}
	if token, err := parseTokenOutput(raw); err == nil && token != "" {
		return token, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		s := strings.TrimSpace(string(raw))
		if s == "" {
			return "", ferr.Config("auth", "empty token file")
		}
		return s, nil
	}
	keys := []string{"key", "access_token", "token", "api_key"}
	if jsonKey != "" {
		keys = append([]string{jsonKey}, keys...)
	}
	if tok := findJSONString(v, keys); tok != "" {
		return tok, nil
	}
	return "", ferr.Config("auth", "no token in "+path)
}

func parseTokenOutput(raw []byte) (string, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return "", ferr.Config("auth", "empty token")
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if tok := findJSONString(obj, []string{"access_token", "key", "token", "api_key"}); tok != "" {
			return tok, nil
		}
	}
	if strings.HasPrefix(s, "{") {
		return "", ferr.Config("auth", "token JSON missing access_token")
	}
	return s, nil
}

func findJSONString(v any, keys []string) string {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range keys {
			if s, ok := t[k].(string); ok && s != "" {
				return s
			}
		}
		for _, child := range t {
			if s := findJSONString(child, keys); s != "" {
				return s
			}
		}
	case []any:
		for _, child := range t {
			if s := findJSONString(child, keys); s != "" {
				return s
			}
		}
	}
	return ""
}

func copyHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
