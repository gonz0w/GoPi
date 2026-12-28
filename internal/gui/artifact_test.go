package gui

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/policy"
	"forge/internal/runtime"
	"forge/internal/session"
	"forge/internal/store"
	"forge/internal/tool"
	"forge/internal/tool/files"
)

func artifactFixture(t *testing.T, name string, data []byte) (*App, event.Event) {
	t.Helper()
	a, _ := sessionTestApp(t)
	ws := t.TempDir()
	a.rt.Cfg.Runtime.Workspace = ws
	a.rt.Cfg.Policies["reader"] = config.Policy{Tools: config.ToolRules{Allow: []string{"files.read"}}, Filesystem: config.FSRules{Read: []string{"workspace/**"}}}
	a.rt.Policies = policy.New(a.rt.Cfg.Policies, ws)
	a.rt.Agents.Register(agent.Agent{Name: "reader", Policy: "reader", Tools: []string{"files.read"}})
	a.rt.Tools = tool.NewRegistry()
	files.Register(a.rt.Tools, files.Options{})
	a.agent = "reader"
	a.sess = session.New("reader", "fake")
	if err := os.WriteFile(filepath.Join(ws, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	r := runtime.Artifact{Kind: "file", Status: "draft", Reference: name, Producer: "reader", Workspace: fmt.Sprintf("%x", sha256.Sum256([]byte(ws))), Digest: tool.Written(name, data).Digest}
	return a, event.New(event.ArtifactRecorded, "runtime/artifact", "turn", a.sess.ID, r)
}

func TestArtifactReopenSession(t *testing.T) {
	a, ev := artifactFixture(t, "report.md", []byte("original"))
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "sessions.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession(ctx, a.sess); err != nil {
		t.Fatal(err)
	}
	pack := event.New(event.WorkflowCompleted, "workflow/build", "pack-turn", a.SessionID(), map[string]any{"workflow": "build", "has_result": true})
	for _, e := range []event.Event{ev, pack, ev} {
		if err := db.SaveEvent(ctx, event.Sanitize(e)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a.rt.Store = db
	a.rt.Sessions = session.NewManager(db)
	a.sess, err = a.rt.LoadSession(ctx, a.SessionID())
	if err != nil {
		t.Fatal(err)
	}
	a.hydrate()
	a.apply(ev)
	drainSessionWorkers(a)
	if len(a.cards) != 2 || len(a.blocks) != 2 || a.cards[ev.ID].state != "matches recorded digest" || a.cards[pack.ID].receipt.Status != "draft" {
		t.Fatal(a.blocks)
	}
	a.restoreBlocks(nil)
	if len(a.blocks) != 2 {
		t.Fatal("lost outputs in reconciliation")
	}
	if err := os.WriteFile(filepath.Join(a.rt.Cfg.Runtime.Workspace, "report.md"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.hydrate()
	drainSessionWorkers(a)
	if a.cards[ev.ID].state != "changed" {
		t.Fatal(a.cards[ev.ID].state)
	}
}

func TestArtifactSessionOwnership(t *testing.T) {
	a, ev := artifactFixture(t, "result", []byte("sample"))
	foreign := ev
	foreign.SessionID = "elsewhere"
	a.apply(foreign)
	forged := ev
	forged.Source = "model"
	a.apply(forged)
	if len(a.blocks) != 0 {
		t.Fatal("accepted wrong owner or source")
	}
	a.apply(event.ToConversation(foreign, a.SessionID()))
	if len(a.cards) != 1 {
		t.Fatal("missing projected output")
	}
	a.sess = session.New("reader", "fake")
	a.hydrate()
	drainSessionWorkers(a)
	if len(a.cards) != 0 || len(a.blocks) != 0 {
		t.Fatal("stale result escaped session")
	}
}
