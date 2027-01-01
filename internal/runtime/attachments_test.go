package runtime

import (
	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/provider/mtplx"
	"forge/internal/provider/openai"
	"forge/internal/session"
	"forge/internal/tool/files"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type localFixture struct{ *model.Fake }

func (f localFixture) LocalContextModel() model.Model { return f }
func TestAttachmentAuthority(t *testing.T) {
	ctx := t.Context()
	m := localFixture{&model.Fake{Turns: [][]model.ModelEvent{{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}}}}}
	rt, _ := testRuntime(t, m)
	ws := rt.Cfg.Runtime.Workspace
	files.Register(rt.Tools, files.Options{})
	ag := agent.Agent{Name: "reader", Policy: "read", Tools: []string{"files.read"}, Model: "fake", MaxTurns: 1}
	rt.Agents.Register(ag)
	rt.Cfg.Policies["read"] = config.Policy{Tools: config.ToolRules{Allow: []string{"files.read"}}, Filesystem: config.FSRules{Read: []string{"workspace/**"}}}
	rt.Policies = policy.New(rt.Cfg.Policies, ws)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ws, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "func Selected() {}\npassword=private")
	write("big", strings.Repeat("x", 65537))
	if err := os.Symlink(t.TempDir(), filepath.Join(ws, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"big", "../a.go", "outside/file", ".forge/workflow.db"} {
		if _, err := rt.PinAttachment(ctx, "reader", Attachment{Kind: "file", Path: path}); err == nil {
			t.Fatal(path)
		}
	}
	r, err := rt.PinAttachment(ctx, "reader", Attachment{Kind: "symbol", Label: "Selected", Path: "a.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	refs := []Attachment{r}
	attached, err := rt.WithAttachments(ctx, "reader", "review", refs)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New("reader", "fake")
	if err := rt.PromptWithMode(attached, s, "reader", "review", Ask); err != nil {
		t.Fatal(err)
	}
	body := m.Last.Messages[len(m.Last.Messages)-1].Content
	if !strings.Contains(body, "Selected") || strings.Contains(body, "private") || s.Messages[0].Content != "review" {
		t.Fatal("request/session boundary")
	}
	rt.Cfg.Runtime.Context.MaxTokens = 100
	if _, err := rt.WithAttachments(ctx, "reader", "review", refs); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal(err)
	}
	rt.Cfg.Runtime.Context.MaxTokens = 64000
	rt.Models.Register("fake", openai.New("x", "x", "https://example.invalid", ""))
	if _, err := rt.WithAttachments(ctx, "reader", "review", refs); err == nil {
		t.Fatal("remote")
	}
	if err := rt.PromptWithMode(attached, s, "reader", "review", Ask); err == nil {
		t.Fatal("late remote swap")
	}
	rt.Models.Register("fake", m)
	write("a.go", "func Selected() { return }")
	if err := rt.PromptWithMode(attached, s, "reader", "review", Ask); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("accepted a file changed after expansion")
	}
	if _, err := rt.WithAttachments(ctx, "reader", "review", refs); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	rt.Policies = policy.New(nil, ws)
	if _, err := rt.WithAttachments(ctx, "reader", "review", refs); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatal(err)
	}
	if localContextModel(mtplx.New("x", "x", "http://127.0.0.1:8080/v1", "")) == nil || localContextModel(mtplx.New("x", "x", "https://example.invalid", "")) != nil {
		t.Fatal("model capability")
	}
}
