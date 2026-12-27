package policy

import (
	"path/filepath"
	"testing"

	"forge/internal/config"
	"forge/internal/ferr"
)

func TestPolicyToolAndFS(t *testing.T) {
	ws := t.TempDir()
	e := New(map[string]config.Policy{
		"developer": {
			Tools: config.ToolRules{
				Allow: []string{"files.*", "shell.exec"},
				Deny:  []string{"shell.root"},
			},
			Filesystem: config.FSRules{
				Read:  []string{"workspace/**"},
				Write: []string{"workspace/**"},
			},
			Commands: config.CommandRules{Deny: []string{"sudo"}},
		},
	}, ws)
	if d := e.Evaluate(Request{Policy: "developer", ToolID: "files.read"}); !d.Allowed {
		t.Fatal(d.Reason)
	}
	if d := e.Evaluate(Request{Policy: "developer", ToolID: "http.request"}); d.Allowed {
		t.Fatal("http should be denied")
	}
	if err := e.CheckPath("developer", "hello.go", "write"); err != nil {
		t.Fatal(err)
	}
	if err := e.CheckPath("developer", filepath.Join(ws, "..", "outside.txt"), "read"); err == nil || !ferr.IsKind(err, ferr.KindPolicy) {
		t.Fatalf("expected policy deny, got %v", err)
	}
	if err := e.CheckCommand("developer", "sudo reboot"); err == nil {
		t.Fatal("expected command deny")
	}
	for _, command := range []string{"sudo; reboot", "$(sudo whoami)", "'/usr/bin/sudo' whoami"} {
		if err := e.CheckCommand("developer", command); err == nil {
			t.Fatalf("expected command deny for %q", command)
		}
	}
}

func TestCheckNetwork(t *testing.T) {
	e := New(map[string]config.Policy{
		"deny": {
			Network: config.NetworkRules{Default: "deny", Allow: []string{"API.Example.COM", "*.docs.example.com"}},
		},
		"allow": {Network: config.NetworkRules{Default: "ALLOW"}},
	}, t.TempDir())

	for _, tc := range []struct {
		name       string
		policyName string
		host       string
		wantDeny   bool
	}{
		{name: "exact normalized", policyName: "deny", host: "API.EXAMPLE.COM.", wantDeny: false},
		{name: "wildcard subdomain", policyName: "deny", host: "deep.DOCS.EXAMPLE.COM", wantDeny: false},
		{name: "wildcard excludes root", policyName: "deny", host: "docs.example.com", wantDeny: true},
		{name: "wildcard excludes sibling suffix", policyName: "deny", host: "evildocs.example.com", wantDeny: true},
		{name: "default allow", policyName: "allow", host: "any.example", wantDeny: false},
		{name: "empty host", policyName: "allow", host: " ", wantDeny: true},
		{name: "unknown policy", policyName: "missing", host: "api.example.com", wantDeny: true},
		{name: "missing policy", host: "api.example.com", wantDeny: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := e.CheckNetwork(tc.policyName, tc.host)
			if tc.wantDeny {
				if err == nil || !ferr.IsKind(err, ferr.KindPolicy) {
					t.Fatalf("expected policy denial, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMissingPoliciesFailClosed(t *testing.T) {
	e := New(nil, t.TempDir())
	for _, name := range []string{"", "missing"} {
		if d := e.Evaluate(Request{Policy: name, ToolID: "files.read"}); d.Allowed {
			t.Fatalf("policy %q unexpectedly allowed tool", name)
		}
		if err := e.CheckPath(name, "file.go", "read"); err == nil || !ferr.IsKind(err, ferr.KindPolicy) {
			t.Fatalf("policy %q path error = %v", name, err)
		}
		if err := e.CheckCommand(name, "go test ./..."); err == nil || !ferr.IsKind(err, ferr.KindPolicy) {
			t.Fatalf("policy %q command error = %v", name, err)
		}
	}
}

func TestEmptyAllowListDeniesAllToolsAndPaths(t *testing.T) {
	e := New(map[string]config.Policy{"none": {}}, t.TempDir())
	if d := e.Evaluate(Request{Policy: "none", ToolID: "files.read"}); d.Allowed {
		t.Fatal("empty allow list unexpectedly allowed tool")
	}
	if err := e.CheckPath("none", "file.go", "read"); err == nil {
		t.Fatal("empty filesystem rules unexpectedly allowed read")
	}
}
