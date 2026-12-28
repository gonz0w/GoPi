package runtime

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/sandbox"
	"forge/internal/session"
	"forge/internal/tool"
	"forge/internal/tool/files"
	"forge/internal/tool/git"
)

func changeRuntime(t *testing.T) (*Runtime, agent.Agent, <-chan event.Event) {
	t.Helper()
	rt, _ := testRuntime(t, &trackingModel{})
	ws := rt.Cfg.Runtime.Workspace
	files.Register(rt.Tools, files.Options{})
	git.Register(rt.Tools)
	rt.Sandboxes.Register("local", sandbox.NewLocal("local", ws))
	ag := agent.Agent{Name: "default", Sandbox: "local", Policy: "work", Tools: []string{"files.*", "git.status"}}
	rt.Agents.Register(ag)
	rt.Cfg.Policies["work"] = config.Policy{Tools: config.ToolRules{Allow: ag.Tools}, Filesystem: config.FSRules{Read: []string{"workspace/**"}, Write: []string{"workspace/**"}}}
	rt.Policies = policy.New(rt.Cfg.Policies, ws)
	ch, stop := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ChangeRecorded}})
	t.Cleanup(stop)
	return rt, ag, ch
}

func nextChange(t *testing.T, ch <-chan event.Event) (event.Event, Change) {
	t.Helper()
	select {
	case ev := <-ch:
		ev = event.Sanitize(ev)
		c, ok := ChangeFromEvent(ev)
		if !ok {
			t.Fatal(string(ev.Data))
		}
		return ev, c
	case <-time.After(time.Second):
		t.Fatal("no change")
	}
	return event.Event{}, Change{}
}

func TestChangeDirtyIndexAndTurns(t *testing.T) {
	rt, ag, ch := changeRuntime(t)
	ws := rt.Cfg.Runtime.Workspace
	put := func(name, v string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ws, name), []byte(v), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = ws
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	run("init", "-q")
	put("a", "base\nkeep\nbase\n")
	put("other", "original")
	put("old", "rename this")
	run("add", ".")
	run("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base")
	put("a", "staged\nkeep\nbase\n")
	run("add", "a")
	prior := "staged\nkeep\nunstaged\n"
	put("a", prior)
	put("new", "untracked")
	index := func() []byte {
		v, err := os.ReadFile(filepath.Join(ws, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	original := index()
	sess := session.New(ag.Name, "fake")
	ctx := t.Context()
	write := func(turn, path, value string) (event.Event, Change) {
		args, _ := json.Marshal(map[string]string{"path": path, "content": value})
		if _, err := rt.executeTool(ctx, ag, sess, turn, model.ToolCall{ID: "same", Name: "files.write", Arguments: args}); err != nil {
			t.Fatal(err)
		}
		return nextChange(t, ch)
	}
	tr := &toolRuntime{rt: rt, agent: ag, runID: "external", sessionID: sess.ID}
	if tr.gitState(ctx) != nil {
		t.Fatal("trust disabled")
	}
	*rt.Cfg.Security.TrustProjectCommands = true
	ev, c := write("one", "a", "first")
	if c.Prior != "MM" || c.Current != "MM" || c.State != "committed" || c.Kind != "edit" || ev.RunID != "one" || strings.Contains(string(ev.Data), "unstaged") {
		t.Fatal(c)
	}
	if before, after, state := rt.ReadChange(ctx, ag.Name, ev); before != prior || after != "first" || state != "available" {
		t.Fatal(before, after, state)
	}
	if _, _, state := rt.ReadChange(ctx, "worker", ev); state != "inaccessible" {
		t.Fatal(state)
	}
	copyEv := ev
	copyEv.SessionID = "other"
	if _, _, state := rt.ReadChange(ctx, ag.Name, copyEv); state != "baseline expired" {
		t.Fatal(state)
	}
	put("a", "external")
	if _, _, state := rt.ReadChange(ctx, ag.Name, ev); state != "changed" {
		t.Fatal(state)
	}
	ev2, c2 := write("two", "a", "second")
	if before, _, state := rt.ReadChange(ctx, ag.Name, ev2); before != "external" || state != "available" || c2.Before == c.After || ev2.RunID != "two" {
		t.Fatal(c2, state)
	}
	if _, c := write("two", "new", "tracked later"); c.Prior != "??" || c.Kind != "edit" {
		t.Fatal(c)
	}
	if _, c := write("two", "added", "created"); c.Prior != "unlisted" || c.Kind != "addition" {
		t.Fatal(c)
	}
	chain1, _ := write("chain", "a", "third")
	chain2, _ := write("chain", "a", "fourth")
	if before, after, state := rt.ReadTurnChange(ctx, ag.Name, []event.Event{chain1, chain2}); before != "second" || after != "fourth" || state != "available" {
		t.Fatal(before, after, state)
	}
	if _, _, state := rt.ReadTurnChange(ctx, ag.Name, []event.Event{ev2, chain2}); state != "uncertain" {
		t.Fatal(state)
	}
	put("a", "concurrent")
	chain3, _ := write("chain", "a", "fifth")
	if _, _, state := rt.ReadTurnChange(ctx, ag.Name, []event.Event{chain2, chain3}); state != "uncertain" {
		t.Fatal(state)
	}
	if !bytes.Equal(original, index()) {
		t.Fatal("observations changed the index")
	}
	tr.startChanges(ctx, "shell.exec")
	run("mv", "old", "renamed")
	if err := os.Remove(filepath.Join(ws, "other")); err != nil {
		t.Fatal(err)
	}
	staged := index()
	tr.finishChanges(ctx, nil, false)
	_, del := nextChange(t, ch)
	_, mv := nextChange(t, ch)
	if del.Kind != "deletion" || del.Path != "other" || mv.Kind != "rename" || mv.From != "old" || mv.Path != "renamed" || mv.State != "uncertain" || mv.After != "" || !bytes.Equal(staged, index()) {
		t.Fatal(del, mv)
	}
}

func TestChangeBoundsAndConflicts(t *testing.T) {
	rt, ag, ch := changeRuntime(t)
	ws := rt.Cfg.Runtime.Workspace
	ctx := t.Context()
	for _, tc := range []struct{ data, state string }{{"password=private-example", "redacted"}, {"a\x00b", "binary"}, {strings.Repeat("x", baselineBytes+1), "too large"}, {"race", "uncertain"}, {"partial", "partial commit"}} {
		tr := &toolRuntime{rt: rt, agent: ag, runID: "turn", sessionID: "session"}
		tr.startChanges(ctx, "files.patch")
		put := func(s string) {
			if err := os.WriteFile(filepath.Join(ws, "x"), []byte(s), 0644); err != nil {
				t.Fatal(err)
			}
		}
		put(tc.data)
		tr.ObserveWrite(ctx, "x")
		if tc.data == "race" {
			put("concurrent")
		}
		tr.ObserveWrite(ctx, "x")
		put("result")
		tr.finishChanges(ctx, []tool.FileReceipt{tool.Written("x", []byte("result"))}, tc.data == "partial")
		ev, c := nextChange(t, ch)
		if c.State != tc.state || strings.Contains(string(ev.Data), "private-example") || len(rt.baselines.entries) > 0 {
			t.Fatal(c)
		}
	}
	for _, s := range []string{"M  truncated", "R  new\x00", strings.Repeat("?? f\x00", 257)} {
		if parseStatus(s, func(s string) string { return s }) != nil {
			t.Fatal("accepted incomplete status")
		}
	}
}

func TestChangeResume(t *testing.T) {
	rt, ag, ch := changeRuntime(t)
	ctx := t.Context()
	path := filepath.Join(rt.Cfg.Runtime.Workspace, "run.yaml")
	if err := os.WriteFile(path, []byte("name: evidence\nnodes:\n  first:\n    type: tool\n    tool: files.write\n    input: {path: one, content: initial}\n  second:\n    type: tool\n    tool: files.write\n    input: {path: folder/two, content: final}\nedges:\n  - {from: START, to: first}\n  - {from: first, to: second}\n  - {from: second, to: END}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	block := filepath.Join(rt.Cfg.Runtime.Workspace, "folder")
	if err := os.WriteFile(block, nil, 0644); err != nil {
		t.Fatal(err)
	}
	sess := session.New(ag.Name, "fake")
	if err := rt.Sessions.Save(ctx, sess); err != nil {
		t.Fatal(err)
	}
	run, _, err := rt.RunGraphFile(ctx, sess, path, graph.State{})
	if err == nil || run == "" {
		t.Fatal(run, err)
	}
	first, c := nextChange(t, ch)
	_, failure := nextChange(t, ch)
	if failure.Kind != "summary" || failure.Node != "second" {
		t.Fatal(failure)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Resume(ctx, run); err != nil {
		t.Fatal(err)
	}
	second, d := nextChange(t, ch)
	if c.Node != "first" || d.Node != "second" || c.GraphRun != run || d.GraphRun != run || first.RunID != run || second.RunID != run || first.SessionID != sess.ID || second.SessionID != sess.ID {
		t.Fatal(c, d)
	}
}
