package gui

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/pack"
	"forge/internal/planning"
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

func TestArtifactEvidenceReplay(t *testing.T) {
	a, file := artifactFixture(t, "report.md", []byte("sample"))
	r := runtime.Artifact{Kind: "checks", Status: "partial", Producer: "worker", Workspace: fmt.Sprintf("%x", sha256.Sum256([]byte(a.rt.Cfg.Runtime.Workspace))), Reference: "task", Evidence: 3, Checks: &tool.CheckSummary{Passed: 1, Failed: 1, Skipped: 1, FirstFailure: 2, Name: "format"}}
	fail := event.Sanitize(event.New(event.ArtifactRecorded, "runtime/artifact", "turn", a.SessionID(), r))
	r.Status = "verified"
	r.Checks = &tool.CheckSummary{Passed: 3}
	retry := event.Sanitize(event.New(event.ArtifactRecorded, "runtime/artifact", "retry", a.SessionID(), r))
	pack := event.New(event.WorkflowCompleted, "workflow/build", "turn", a.SessionID(), map[string]any{"workflow": "build", "has_result": true})
	a.hydrateWorkflowBlocks([]event.Event{file, fail, fail, pack, retry})
	drainSessionWorkers(a)
	if len(a.cards) != 4 || a.cards[retry.ID].receipt.Status != "verified" {
		t.Fatal(a.cards)
	}
	a.openEvidence(a.cards[pack.ID])
	if len(a.evidence.outputs) != 2 {
		t.Fatal(a.evidence.outputs)
	}
	a.openEvidence(a.cards[fail.ID])
	p := a.evidence
	rows := strings.Join(p.rows, " ")
	if !strings.Contains(rows, "1 passed · 1 failed · 1 skipped") || !strings.Contains(rows, "check 2 of 3 · format") {
		t.Fatal(rows)
	}
	a.editor.SetText("keep")
	a.investigate(p)
	if a.editor.Text() != "keep" {
		t.Fatal("overwrote draft")
	}
	a.editor.SetText("")
	a.investigate(p)
	if a.busy || !strings.Contains(a.editor.Text(), "check 2") || a.evidence != nil {
		t.Fatal("draft")
	}
	a.editor.SetText("")
	a.investigate(p)
	if a.editor.Text() != "" {
		t.Fatal("stale panel")
	}
}

func TestArtifactAttemptEvidence(t *testing.T) {
	a, _ := artifactFixture(t, "a", nil)
	p := &evidencePanel{card: &artifactCard{receipt: runtime.Artifact{Kind: "attempt", Reference: "one", Workspace: fmt.Sprintf("%x", sha256.Sum256([]byte(a.rt.Cfg.Runtime.Workspace)))}}}
	a.project.Graph.Evidence = []planning.GraphEvidenceRef{{ID: "e", AttemptID: "one", CriterionID: "criterion-1", URI: "private"}, {ID: "wrong", AttemptID: "two"}}
	rows := strings.Join(a.attemptRows(p), " ")
	if rows != "Evidence e · criterion criterion-1" {
		t.Fatal(rows)
	}
	a.rt.Cfg.Runtime.Workspace = t.TempDir()
	if len(a.attemptRows(p)) != 0 {
		t.Fatal("cross-workspace evidence")
	}
}

func artifactPack(t *testing.T, views string) *pack.Registry {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "reports")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte("id: reports\nname: Reports\nartifact_views:\n  version: 1\n  mappings:\n"+views), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := pack.Load(root)
	if err != nil || len(r.Diagnostics()) != 0 {
		t.Fatal(err, r.Diagnostics())
	}
	return r
}

const reportViews = `    - {kind: verification, title: Verification report, icon: report, viewer: evidence, actions: [activity]}
    - {kind: file, title: Source file, icon: file, viewer: activity, actions: []}
`

func TestArtifactPresentationReload(t *testing.T) {
	a := queueApp(t)
	c := &artifactCard{receipt: runtime.Artifact{Kind: "verification", Status: "failed"}}
	a.rt.Packs = artifactPack(t, reportViews)
	p := a.presentation(c)
	if p.copyRef || p.recheck || !p.activity || p.view.Viewer != "evidence" || c.receipt.Status != "failed" {
		t.Fatal(p)
	}
	c.receipt.Kind = "file"
	p = a.presentation(c)
	if p.copyRef || p.recheck || p.activity || p.view.Viewer != "activity" {
		t.Fatal(p)
	}
	c.changes = []event.Event{{}}
	if p = a.presentation(c); p.view.Title != "" || !p.activity || p.copyRef || p.recheck {
		t.Fatal(p)
	}
	c.changes = nil
	a.rt.Packs = artifactPack(t, "    []\n")
	if p = a.presentation(c); p.view.Title != "" || !p.activity || !p.copyRef || !p.recheck {
		t.Fatal(p)
	}
}
