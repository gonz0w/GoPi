package connect

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"forge/internal/execution"
)

type authRunner struct {
	ctx     context.Context
	command []string
	opts    execution.Options
	result  execution.Result
	err     error
}

func (r *authRunner) Run(ctx context.Context, command []string, opts execution.Options) (execution.Result, error) {
	r.ctx, r.command, r.opts = ctx, command, opts
	return r.result, r.err
}

func TestFileTokenWalk(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "auth.json")
	raw, _ := json.Marshal(map[string]any{
		"https://auth.x.ai::abc": map[string]any{
			"key":   "sess-token",
			"email": "a@b.c",
		},
	})
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	tok, headers, err := ResolveAuth(context.Background(), nil, AuthSpec{Type: "file_token", Path: p, JSONKey: "key"}, "")
	if err != nil || tok != "sess-token" {
		t.Fatalf("%v %q", err, tok)
	}
	if headers == nil {
		t.Fatal("headers")
	}
}

func TestAPIKeyEnv(t *testing.T) {
	t.Setenv("FORGE_TEST_KEY", "from-env")
	tok, _, err := ResolveAuth(context.Background(), nil, AuthSpec{Type: "api_key", Env: "FORGE_TEST_KEY"}, "")
	if err != nil || tok != "from-env" {
		t.Fatalf("%v %q", err, tok)
	}
	tok, _, err = ResolveAuth(context.Background(), nil, AuthSpec{Type: "api_key"}, "pasted")
	if err != nil || tok != "pasted" {
		t.Fatalf("%v %q", err, tok)
	}
}

func TestCommandAuthUsesRunnerAndRejectsTruncatedOutput(t *testing.T) {
	runner := &authRunner{result: execution.Result{Stdout: "token"}}
	ctx := context.Background()
	if _, _, err := ResolveAuth(ctx, runner, AuthSpec{Type: "command", Command: "printf token", Timeout: "invalid"}, ""); err == nil {
		t.Fatal("expected invalid timeout error")
	}
	token, _, err := ResolveAuth(ctx, runner, AuthSpec{Type: "command", Command: "printf token", Timeout: "2s", MaxOutputBytes: 4}, "")
	if err != nil {
		t.Fatal(err)
	}
	if token != "token" {
		t.Fatalf("token=%q", token)
	}
	if runner.ctx != ctx || runner.opts.Timeout != 2*time.Second || runner.opts.MaxOutputBytes != 4 {
		t.Fatalf("runner call: ctx=%v opts=%+v", runner.ctx, runner.opts)
	}
	if len(runner.command) != 3 || runner.command[2] != "printf token" {
		t.Fatalf("command=%q", runner.command)
	}

	runner.result.StdoutTruncated = true
	if _, _, err := ResolveAuth(ctx, runner, AuthSpec{Type: "command", Command: "printf token"}, ""); err == nil {
		t.Fatal("expected truncated output error")
	}
}

func TestEndpointRejectsPlaintextBeforeResolvingCredentials(t *testing.T) {
	runner := &authRunner{result: execution.Result{Stdout: "secret"}}
	manager := &Manager{
		Catalog: &Catalog{specs: map[string]Spec{
			"remote": {
				ID:      "remote",
				BaseURL: "http://example.com/v1",
				Auth:    []AuthSpec{{ID: "none", Type: "api_key", Optional: true}},
			},
			"local-command": {
				ID:      "local-command",
				BaseURL: "http://127.0.0.1:8000/v1",
				Auth:    []AuthSpec{{ID: "command", Type: "command", Command: "print-token"}},
			},
		}},
		Runner: runner,
	}
	if _, err := manager.Endpoint(context.Background(), Connection{Provider: "remote", Auth: "none"}, ""); err == nil {
		t.Fatal("expected remote plaintext rejection")
	}
	if _, err := manager.Endpoint(context.Background(), Connection{Provider: "local-command", Auth: "command"}, ""); err == nil {
		t.Fatal("expected loopback credential rejection")
	}
	if len(runner.command) != 0 {
		t.Fatalf("auth command ran before URL rejection: %v", runner.command)
	}
}
