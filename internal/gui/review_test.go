package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/policy"
	"forge/internal/runtime"
	"forge/internal/session"
	"gioui.org/io/key"
)

func TestReviewPatch(t *testing.T) {
	for _, tc := range []struct {
		old, next, want string
		add             bool
	}{
		{"staged\nlocal\n", "staged\nnew\n", "--- a/a\n+++ b/a\n@@ -1,2 +1,2 @@\n staged\n-local\n+new\n", false},
		{"", "created\n", "--- /dev/null\n+++ b/a\n@@ -0,0 +1 @@\n+created\n", true},
		{"gone\n", "", "--- a/a\n+++ b/a\n@@ -1 +0,0 @@\n-gone\n", false},
		{"old", "new", "--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n", false},
		{"a\n1\n2\n3\n4\n5\n6\n7\nb\n", "x\n1\n2\n3\n4\n5\n6\n7\ny\n", "--- a/a\n+++ b/a\n@@ -1,4 +1,4 @@\n-a\n+x\n 1\n 2\n 3\n@@ -6,4 +6,4 @@\n 5\n 6\n 7\n-b\n+y\n", false},
	} {
		d := unifiedReview("a", tc.old, tc.next, tc.add)
		if d.patch != tc.want || strings.Join(d.source, "") != tc.next {
			t.Fatalf("got %q want %q", d.patch, tc.want)
		}
	}
	for _, n := range []int{1100, 3000} {
		d := unifiedReview("a", strings.Repeat("a\n", n), strings.Repeat("b\n", n), false)
		if d.notice == "" || d.patch != "" {
			t.Fatal("partial patch")
		}
	}
}

func TestReviewNavigation(t *testing.T) {
	a, artifact := artifactFixture(t, "a", []byte("abc"))
	ar, _ := runtime.ArtifactFromEvent(artifact)
	record := func(path, kind, from string) event.Event {
		c := runtime.Change{Path: path, Kind: kind, From: from, Prior: "unlisted", Current: " D", State: "uncertain", Producer: "reader", Workspace: ar.Workspace}
		return event.New(event.ChangeRecorded, "runtime/change", "example", a.SessionID(), c)
	}
	rename, del := record("b", "rename", "old"), record("a", "deletion", "")
	a.editor.SetText("draft")
	a.hydrateWorkflowBlocks([]event.Event{rename, del})
	a.apply(del)
	c := a.cards["review:example"]
	if c == nil || len(c.changes) != 2 || len(a.blocks) != 1 || a.preview != nil {
		t.Fatal("eager or duplicate review")
	}
	a.openReview(c, 0, false)
	a.onKey(key.Event{Name: key.NameDownArrow, Modifiers: key.ModShortcut})
	drainSessionWorkers(a)
	r := a.preview.review
	if r.index != 1 || r.files[0].last.Kind != "deletion" || r.files[1].last.From != "old" || !strings.Contains(r.detail.notice, "uncertain") || r.detail.patch != "" {
		t.Fatal(r)
	}
	r.setDetail(unifiedReview("a", "old\n", "new\n", false))
	if r.detail.added != 1 || r.detail.removed != 1 || len(r.rows) != 3 {
		t.Fatal(r)
	}
	r.folded[0] = true
	r.rebuild()
	if len(r.rows) != 1 {
		t.Fatal(r.rows)
	}
	a.reviewKey(key.NameRightArrow)
	if !r.source || r.rows[0].text != "new" {
		t.Fatal(r.rows)
	}
	a.reviewKey(key.NameLeftArrow)
	if r.source || r.rows[0].toggle != 0 {
		t.Fatal(r.rows)
	}
	a.agent = "worker"
	a.openReview(c, 0, true)
	drainSessionWorkers(a)
	if !strings.Contains(a.preview.review.detail.notice, "denied") || a.clipText != "" {
		t.Fatal("copy without access")
	}
	a.onKey(key.Event{Name: key.NameEscape})
	if a.preview != nil || a.editor.Text() != "draft" {
		t.Fatal("lost draft")
	}
}

func reviewWriteFixture(t *testing.T, prior, next string) (*App, *artifactCard, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	cfg := config.Defaults()
	ws := t.TempDir()
	t.Chdir(ws)
	cfg.Runtime.Workspace = ws
	cfg.Store.Path = filepath.Join(home, "review.db")
	rt, err := runtime.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	cfg.Policies["review"] = config.Policy{Tools: config.ToolRules{Allow: []string{"files.*"}}, Filesystem: config.FSRules{Read: []string{"workspace/**"}, Write: []string{"workspace/**"}}}
	rt.Policies = policy.New(cfg.Policies, ws)
	rt.Agents.Register(agent.Agent{Name: "default", Policy: "review", Tools: []string{"files.*"}})
	a, _ := sessionTestApp(t)
	a.rt = rt
	a.agent = "default"
	a.sess = session.New("default", "fixture")
	workflow := filepath.Join(ws, "review.yaml")
	if err := os.WriteFile(workflow, []byte(fmt.Sprintf("name: review\nnodes:\n  edit:\n    type: tool\n    tool: files.write\n    input: {path: sample, content: %q}\nedges:\n  - {from: START, to: edit}\n  - {from: edit, to: END}\n", next)), 0644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(ws, "sample")
	put := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put(prior)
	ch, stop := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ChangeRecorded}})
	defer stop()
	run, _, err := rt.RunGraphFile(t.Context(), a.sess, workflow, graph.State{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		a.apply(ev)
	default:
		t.Fatal("no change event")
	}
	card := a.cards["review:"+run]
	if card == nil {
		t.Fatal("no review card")
	}
	return a, card, file
}
func TestReviewCopyRechecksDigest(t *testing.T) {
	a, card, file := reviewWriteFixture(t, "prior text", "new text")
	a.openReview(card, 0, true)
	drainSessionWorkers(a)
	want := unifiedReview("sample", "prior text", "new text", false).patch
	if a.clipText != want {
		t.Fatal(a.clipText, a.preview.review.detail)
	}
	a.clipText = ""
	if err := os.WriteFile(file, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	a.openReview(card, 0, true)
	drainSessionWorkers(a)
	if a.clipText != "" || !strings.Contains(a.preview.review.detail.notice, "changed") {
		t.Fatal("stale patch copied")
	}
}
