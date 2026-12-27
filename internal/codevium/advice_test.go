package codevium

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
)

func TestAdviceIsScopedAndBounded(t *testing.T) {
	s := readyTask()
	good := approval{Task: s.Task.ID, Topic: "integer-boundaries", Endpoint: "https://example.invalid/v1", Model: "fixture", MaxTokens: 120, Expires: time.Now().Unix() + 20}
	for _, change := range []func(*approval){
		func(a *approval) { a.Task = "other" },
		func(a *approval) { a.Topic = "include source" },
		func(a *approval) { a.Endpoint = "http://example.com" },
		func(a *approval) { a.Endpoint = "https://a:b@example.com" },
		func(a *approval) { a.MaxTokens = 0 },
		func(a *approval) { a.MaxTokens = 9999 },
		func(a *approval) { a.Expires = 1 },
	} {
		bad := good
		change(&bad)
		if bad.allowed(s) {
			t.Fatal("unsafe approval accepted")
		}
	}
	if !good.allowed(s) {
		t.Fatal("valid approval rejected")
	}
	m := &fixedModel{}
	a := advisor{policy: good, remote: m}
	if _, err := a.hint(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if _, err := a.hint(t.Context(), s); err == nil {
		t.Fatal("second request permitted")
	}
	if len(m.requests) != 1 {
		t.Fatal("unexpected remote calls")
	}
	r := m.requests[0]
	if r.MaxTokens != 120 || len(r.Tools) != 0 || len(r.Messages) != 2 || strings.Contains(r.Messages[1].Content, s.Task.ID) || r.Messages[1].Content != good.Topic {
		t.Fatal("request exceeded authority")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (&advisor{policy: good, remote: m}).hint(ctx, s); err == nil {
		t.Fatal("cancelled advice allowed")
	}
}

var _ model.Model = (*fixedModel)(nil)

func TestAdviceProfileSingleUseAcrossProcesses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FORGE_ADVICE_TOKEN", "fixture")
	dir := filepath.Join(home, ".forge")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "codevium-advice.yaml")
	s := readyTask()
	yaml := fmt.Sprintf("task: %q\nendpoint: https://example.invalid/v1\nmodel: fixture\ntopic: string-handling\nmax_tokens: 96\nexpires_unix: %d\n", s.Task.ID, time.Now().Unix()+60)
	if err := os.WriteFile(file, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		a, err := loadAdvisor()
		if err != nil {
			t.Fatal(err)
		}
		a.remote = &fixedModel{}
		if _, err = a.hint(t.Context(), s); (err == nil) != (i == 0) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := os.WriteFile(file, []byte(yaml+"tools: [shell]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAdvisor(); err == nil {
		t.Fatal("unknown field accepted")
	}
	if err := os.WriteFile(file, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAdvisor(); err == nil {
		t.Fatal("public policy accepted")
	}
}
