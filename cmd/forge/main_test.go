package main

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"forge/internal/authz"
	"forge/internal/buildinfo"
	"forge/internal/config"
	"forge/internal/ferr"
	"forge/internal/graph"
	"gopkg.in/yaml.v3"
)

func TestLocalUserContext(t *testing.T) {
	ctx := localUserContext(context.Background(), "session-1")
	principal, ok := authz.PrincipalFrom(ctx)
	if !ok {
		t.Fatal("local user principal missing")
	}
	if principal.AgentID != "local-user" || principal.SessionID != "session-1" || !principal.Human {
		t.Fatalf("principal=%+v", principal)
	}
}

func TestConfigEffectiveRedactsSecrets(t *testing.T) {
	cfg := config.Defaults()
	cfg.Providers["openai"] = config.Provider{
		Type:    "openai",
		APIKey:  "provider-secret",
		BaseURL: "https://alice:provider-password@api.example/v1?ToKeN=one&ToKeN=two&api_KEY=three&SiGnAtUrE=four#models",
	}
	cfg.Tools.MCP.Servers["remote"] = config.MCPServer{
		URL: "https://bob@mcp.example/sse?session=first&session=second#tools",
		Headers: map[string]string{
			"Authorization": "Bearer authorization-secret",
			"Cookie":        "session=cookie-secret",
			"X-Arbitrary":   "arbitrary-header-secret",
		},
		Env: map[string]string{
			"DATABASE_URL": "arbitrary-env-secret",
		},
	}

	output := captureStdout(t, func() {
		if code := cmdConfig(cfg, []string{"effective"}); code != 0 {
			t.Fatalf("cmdConfig() code = %d", code)
		}
	})
	if strings.Contains(output, "provider-secret") || strings.Contains(output, "authorization-secret") ||
		strings.Contains(output, "cookie-secret") || strings.Contains(output, "arbitrary-header-secret") ||
		strings.Contains(output, "arbitrary-env-secret") {
		t.Fatalf("effective config leaked a secret:\n%s", output)
	}

	var effective config.Config
	if err := yaml.Unmarshal([]byte(output), &effective); err != nil {
		t.Fatalf("parse effective config: %v", err)
	}
	if got := effective.Providers["openai"].APIKey; got != redactedValue {
		t.Errorf("provider API key = %q", got)
	}
	server := effective.Tools.MCP.Servers["remote"]
	for name, got := range server.Headers {
		if got != redactedValue {
			t.Errorf("header %s = %q", name, got)
		}
	}
	for name, got := range server.Env {
		if got != redactedValue {
			t.Errorf("env %s = %q", name, got)
		}
	}
	assertSanitizedURL(t, effective.Providers["openai"].BaseURL, urlExpectation{
		host: "api.example", path: "/v1", fragment: "models", username: redactedValue,
		password: redactedValue,
		query: map[string][]string{
			"ToKeN":     {redactedValue, redactedValue},
			"api_KEY":   {redactedValue},
			"SiGnAtUrE": {redactedValue},
		},
	})
	assertSanitizedURL(t, server.URL, urlExpectation{
		host: "mcp.example", path: "/sse", fragment: "tools", username: redactedValue,
		query: map[string][]string{"session": {redactedValue, redactedValue}},
	})
}

func TestSanitizeConfigMalformedURLsFailClosedWhenCredentialsArePossible(t *testing.T) {
	cfg := config.Defaults()
	cfg.Providers["bad-userinfo"] = config.Provider{BaseURL: "https://user:password@example.com/%zz"}
	cfg.Providers["query"] = config.Provider{BaseURL: "https://example.com/v1?token=%zz"}
	cfg.Providers["diagnostic"] = config.Provider{BaseURL: "https://example.com/%zz"}

	sanitized := sanitizeConfig(cfg)
	if got := sanitized.Providers["bad-userinfo"].BaseURL; got != redactedValue {
		t.Errorf("credentialed malformed URL = %q", got)
	}
	if got := sanitized.Providers["query"].BaseURL; got != redactedValue {
		t.Errorf("query malformed URL = %q", got)
	}
	if got := sanitized.Providers["diagnostic"].BaseURL; got != "https://example.com/%zz" {
		t.Errorf("non-credential malformed URL = %q", got)
	}
	if got := cfg.Providers["bad-userinfo"].BaseURL; got != "https://user:password@example.com/%zz" {
		t.Errorf("live malformed URL mutated to %q", got)
	}
}

func TestSanitizeConfigDoesNotMutateOrAliasConfig(t *testing.T) {
	cfg := config.Defaults()
	cfg.Providers["openai"] = config.Provider{
		APIKey:  "provider-secret",
		BaseURL: "https://user:password@api.example/v1?token=provider-token#models",
	}
	cfg.Agents["default"] = config.Agent{Tools: []string{"files.read"}}
	cfg.Tools.MCP.Servers["remote"] = config.MCPServer{
		URL:     "https://user:password@mcp.example/sse?key=mcp-key#tools",
		Headers: map[string]string{"Authorization": "Bearer secret"},
		Env:     map[string]string{"TOKEN": "env-secret"},
	}

	sanitized := sanitizeConfig(cfg)
	server := sanitized.Tools.MCP.Servers["remote"]
	server.Headers["Authorization"] = "changed"
	server.Env["TOKEN"] = "changed"
	sanitized.Tools.MCP.Servers["remote"] = server
	sanitized.Providers["openai"] = config.Provider{APIKey: "changed"}
	agent := sanitized.Agents["default"]
	agent.Tools[0] = "changed"
	sanitized.Agents["default"] = agent

	originalServer := cfg.Tools.MCP.Servers["remote"]
	if got := cfg.Providers["openai"].APIKey; got != "provider-secret" {
		t.Errorf("provider API key mutated to %q", got)
	}
	if got := cfg.Providers["openai"].BaseURL; got != "https://user:password@api.example/v1?token=provider-token#models" {
		t.Errorf("provider URL mutated to %q", got)
	}
	if got := originalServer.URL; got != "https://user:password@mcp.example/sse?key=mcp-key#tools" {
		t.Errorf("MCP URL mutated to %q", got)
	}
	if got := originalServer.Headers["Authorization"]; got != "Bearer secret" {
		t.Errorf("Authorization header mutated to %q", got)
	}
	if got := originalServer.Env["TOKEN"]; got != "env-secret" {
		t.Errorf("MCP env mutated to %q", got)
	}
	if got := cfg.Agents["default"].Tools[0]; got != "files.read" {
		t.Errorf("agent tools mutated to %q", got)
	}
}

type urlExpectation struct {
	host     string
	path     string
	fragment string
	username string
	password string
	query    map[string][]string
}

func assertSanitizedURL(t *testing.T, raw string, want urlExpectation) {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse sanitized URL %q: %v", raw, err)
	}
	if parsed.Scheme != "https" || parsed.Host != want.host || parsed.Path != want.path || parsed.Fragment != want.fragment {
		t.Errorf("sanitized URL structure = scheme %q host %q path %q fragment %q", parsed.Scheme, parsed.Host, parsed.Path, parsed.Fragment)
	}
	if parsed.User == nil || parsed.User.Username() != want.username {
		t.Errorf("sanitized URL username = %v", parsed.User)
	}
	password, _ := parsed.User.Password()
	if password != want.password {
		t.Errorf("sanitized URL password = %q", password)
	}
	query := parsed.Query()
	if len(query) != len(want.query) {
		t.Errorf("sanitized URL query = %#v", query)
	}
	for key, values := range want.query {
		got := query[key]
		if strings.Join(got, "\x00") != strings.Join(values, "\x00") {
			t.Errorf("sanitized URL query %q = %#v, want %#v", key, got, values)
		}
	}
}

func TestVersionCommands(t *testing.T) {
	oldVersion, oldCommit, oldDate := buildinfo.Version, buildinfo.Commit, buildinfo.Date
	buildinfo.Version, buildinfo.Commit, buildinfo.Date = "v1.2.3", "abc123", "2026-08-30T12:00:00Z"
	t.Cleanup(func() {
		buildinfo.Version, buildinfo.Commit, buildinfo.Date = oldVersion, oldCommit, oldDate
	})

	want := "forge v1.2.3 (commit abc123, date 2026-08-30T12:00:00Z)\n"
	for _, args := range [][]string{{"--version"}, {"version"}} {
		output := captureStdout(t, func() {
			if code := run(args); code != 0 {
				t.Fatalf("run(%v) code = %d", args, code)
			}
		})
		if output != want {
			t.Errorf("run(%v) output = %q, want %q", args, output, want)
		}
	}
}

func TestFinishApplicationPropagatesCloseErrors(t *testing.T) {
	tests := []struct {
		name       string
		result     commandResult
		runtimeErr error
		loggingErr error
		wantCode   int
		wantOutput string
	}{
		{
			name:       "runtime close failure changes successful command to failure",
			runtimeErr: errors.New("runtime close failed"),
			wantCode:   1,
			wantOutput: "runtime close failed\n",
		},
		{
			name:       "log close failure changes successful command to failure",
			loggingErr: errors.New("log close failed"),
			wantCode:   1,
			wantOutput: "log close failed\n",
		},
		{
			name:       "close failures join typed command failure",
			result:     commandResult{err: ferr.Graph("run", "command failed")},
			runtimeErr: errors.New("runtime close failed"),
			loggingErr: errors.New("log close failed"),
			wantCode:   5,
			wantOutput: "graph: command failed\nruntime close failed\nlog close failed\n",
		},
		{
			name:       "close failures preserve explicit usage code",
			result:     commandResult{err: errors.New("usage failed"), code: 2},
			runtimeErr: errors.New("runtime close failed"),
			loggingErr: errors.New("log close failed"),
			wantCode:   2,
			wantOutput: "usage failed\nruntime close failed\nlog close failed\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			closeCalls := 0
			logCloseCalls := 0
			var closeOrder []string
			closeRuntime := sync.OnceValue(func() error {
				closeCalls++
				closeOrder = append(closeOrder, "runtime")
				return tt.runtimeErr
			})
			closeLogging := sync.OnceValue(func() error {
				logCloseCalls++
				closeOrder = append(closeOrder, "logging")
				return tt.loggingErr
			})
			output := captureStderr(t, func() {
				if code := finishApplication(tt.result, closeRuntime, closeLogging); code != tt.wantCode {
					t.Errorf("finishApplication() code = %d, want %d", code, tt.wantCode)
				}
			})
			if closeCalls != 1 {
				t.Errorf("runtime close calls = %d, want 1", closeCalls)
			}
			if logCloseCalls != 1 {
				t.Errorf("log close calls = %d, want 1", logCloseCalls)
			}
			if got := strings.Join(closeOrder, ","); got != "runtime,logging" {
				t.Errorf("close order = %q, want runtime,logging", got)
			}
			if output != tt.wantOutput {
				t.Errorf("finishApplication() stderr = %q, want %q", output, tt.wantOutput)
			}
		})
	}
}

func TestParseRunInputValues(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want graph.State
	}{
		{name: "boolean", args: []string{"--input", "enabled=true"}, want: graph.State{"enabled": true}},
		{name: "number", args: []string{"--input", "ratio=2.5"}, want: graph.State{"ratio": 2.5}},
		{name: "integer", args: []string{"--input", "retries=3"}, want: graph.State{"retries": int64(3)}},
		{name: "array", args: []string{`tags=["cli",2]`}, want: graph.State{"tags": []any{"cli", int64(2)}}},
		{name: "object", args: []string{`--input=options={"dry_run":false,"count":2}`}, want: graph.State{"options": map[string]any{"dry_run": false, "count": int64(2)}}},
		{name: "null", args: []string{"--input", "optional=null"}, want: graph.State{"optional": nil}},
		{name: "JSON string", args: []string{`--input`, `title="hello"`}, want: graph.State{"title": "hello"}},
		{name: "unquoted string", args: []string{"--input", "title=hello world"}, want: graph.State{"title": "hello world"}},
		{name: "empty string", args: []string{"title="}, want: graph.State{"title": ""}},
		{name: "non-JSON text retains equals", args: []string{"expression=a=b"}, want: graph.State{"expression": "a=b"}},
		{name: "malformed scalar JSON is text", args: []string{"version=01"}, want: graph.State{"version": "01"}},
		{
			name: "repeated inputs",
			args: []string{"--input", "enabled=true", "count=2", "--input=note=plain"},
			want: graph.State{"enabled": true, "count": int64(2), "note": "plain"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseRunInput(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseRunInput()=%#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestParseRunInputErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing value", args: []string{"--input"}, want: "--input requires k=v"},
		{name: "missing equals", args: []string{"--input", "enabled"}, want: `input "enabled" must use k=v`},
		{name: "bare missing equals", args: []string{"enabled"}, want: `input "enabled" must use k=v`},
		{name: "empty key", args: []string{"=true"}, want: "input key cannot be empty"},
		{name: "unknown option", args: []string{"--other=value"}, want: `unexpected option "--other=value"`},
		{name: "malformed object", args: []string{`options={"broken":}`}, want: `input "options" has invalid JSON value`},
		{name: "malformed array", args: []string{`tags=[1,`}, want: `input "tags" has invalid JSON value`},
		{name: "malformed quoted string", args: []string{`title="unterminated`}, want: `input "title" has invalid JSON value`},
		{name: "out of range number", args: []string{"size=1e400"}, want: `number "1e400" is out of range`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseRunInput(tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseRunInput() error=%v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestParseRunInputMatchesStrictStateTypes(t *testing.T) {
	input, err := parseRunInput([]string{
		"enabled=true",
		"ratio=2.5",
		"retries=3",
		`tags=["cli"]`,
		`options={"dry_run":false}`,
		`title="release"`,
		"optional=null",
	})
	if err != nil {
		t.Fatal(err)
	}
	workflow := &graph.Graph{State: map[string]graph.StateField{
		"enabled":  {Type: "boolean"},
		"ratio":    {Type: "number"},
		"retries":  {Type: "integer"},
		"tags":     {Type: "array"},
		"options":  {Type: "object"},
		"title":    {Type: "string"},
		"optional": {Type: "string"},
	}}
	if err := workflow.ValidateState(input); err != nil {
		t.Fatalf("parsed input does not satisfy strict state fields: %v", err)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = original }()

	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = original }()

	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return string(output)
}
