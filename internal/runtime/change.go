package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/tool"
)

const (
	maxChanges    = 32
	baselineBytes = 32 << 10
)

// Change is durable metadata. The enclosing event owns the session and run.
// A workspace observation alone never supplies a committed digest.
type Change struct {
	Path      string `json:"path,omitempty"`
	From      string `json:"from,omitempty"`
	Producer  string `json:"producer"`
	Workspace string `json:"workspace"`
	GraphRun  string `json:"graph_run,omitempty"`
	Node      string `json:"node,omitempty"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
	Prior     string `json:"prior"`
	Current   string `json:"current"`
	Kind      string `json:"kind"`
	State     string `json:"state"`
}

func localReference(p string) bool {
	return safeReference(p) && filepath.IsLocal(p) && filepath.Clean(p) == p && p != "."
}

func ChangeFromEvent(ev event.Event) (Change, bool) {
	var c Change
	if ev.Type != event.ChangeRecorded || ev.Source != "runtime/change" || ev.ID == "" || ev.RunID == "" || ev.SessionID == "" ||
		len(ev.Data) > 4096 || json.Unmarshal(ev.Data, &c) != nil || !safeReference(c.Producer) || !validDigest(c.Workspace) {
		return Change{}, false
	}
	if c.Kind == "summary" {
		return c, c.Path == "" && c.From == "" && c.State == "unavailable or incomplete" && c.After == "" && c.Before == ""
	}
	if !localReference(c.Path) || (c.From != "" && !localReference(c.From)) ||
		!safeReference(c.Kind) || !safeReference(c.State) || !validLabel(c.Prior) || !validLabel(c.Current) ||
		(c.Before != "" && !validDigest(c.Before)) || (c.After != "" && !validDigest(c.After)) || (c.State == "committed" && c.After == "") {
		return Change{}, false
	}
	return c, true
}

type baseline struct{ digest, state, text string }
type changeSet struct {
	attempt  string
	prior    map[string]gitEntry
	files    map[string]baseline
	overflow bool
}
type baselineEntry struct {
	checkpoint       *restoreCheckpoint
	id, session, run string
	change           Change
	text             string
}
type baselineCache struct {
	restore sync.Mutex
	mu      sync.Mutex
	entries []baselineEntry
}

func (b *baselineCache) remember(ev event.Event, c Change, text string, cp *restoreCheckpoint) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.entries) == maxChanges {
		b.entries = slices.Delete(b.entries, 0, 1)
	}
	for i := range b.entries {
		e := &b.entries[i]
		if e.change.Workspace == c.Workspace && e.change.Path == c.Path {
			e.checkpoint = nil
			if e.run == ev.RunID && e.session == ev.SessionID {
				cp = nil
			}
		}
	}
	b.entries = append(b.entries, baselineEntry{id: ev.ID, session: ev.SessionID, run: ev.RunID, change: c, text: text, checkpoint: cp})
}

// ReadChange validates current authority and content before returning any text.
func (rt *Runtime) ReadChange(ctx context.Context, viewer string, ev event.Event) (string, string, string) {
	c, ok := ChangeFromEvent(ev)
	if ctx.Err() != nil || rt.Cfg == nil {
		return "", "", "inaccessible"
	}
	if ok && c.Kind == "summary" {
		return "", "", c.State
	}
	if !ok || c.Workspace != workspaceID(rt.Cfg.Runtime.Workspace) || !rt.artifactAccess(viewer, c.Path) || !rt.artifactAccess(c.Producer, c.Path) || (c.From != "" && (!rt.artifactAccess(viewer, c.From) || !rt.artifactAccess(c.Producer, c.From))) {
		return "", "", "inaccessible"
	}
	if c.After == "" || c.State != "committed" {
		return "", "", c.State
	}
	data, state := rt.ReadArtifact(ctx, viewer, Artifact{Kind: "file", Status: "draft", Reference: c.Path, Producer: c.Producer, Workspace: c.Workspace, Digest: c.After})
	if state != "matches recorded digest" {
		return "", "", state
	}
	if len(data) > baselineBytes {
		return "", "", "too large"
	}
	after := string(data)
	if !utf8.ValidString(after) || strings.ContainsRune(after, 0) {
		return "", "", "binary"
	}
	if event.SanitizeText(after) != after {
		return "", "", "redacted"
	}
	rt.baselines.mu.Lock()
	defer rt.baselines.mu.Unlock()
	for _, e := range rt.baselines.entries {
		if e.id == ev.ID && e.run == ev.RunID && e.session == ev.SessionID && c == e.change {
			return e.text, after, "available"
		}
	}
	return "", "", "baseline expired"
}

func (t *toolRuntime) startChanges(ctx context.Context, name string) {
	switch name {
	case "files.write", "files.patch", "shell.exec", "code.format":
		if t.runID != "" && t.sessionID != "" {
			t.changes = &changeSet{prior: t.gitState(ctx), files: make(map[string]baseline)}
			if t.agent.LifecycleGated && (name == "files.write" || name == "files.patch") {
				t.changes.attempt = t.rt.restoreAttempt(ctx, t.agent.Name, t.sessionID, t.runID)
			}
		}
	}
}

func (t *toolRuntime) reference(path string) string {
	if filepath.IsAbs(path) {
		var err error
		path, err = filepath.Rel(t.Workspace(), path)
		if err != nil {
			return ""
		}
	}
	path = filepath.Clean(path)
	if !localReference(path) || !t.rt.artifactAccess(t.agent.Name, path) {
		return ""
	}
	return path
}

func (t *toolRuntime) ObserveWrite(ctx context.Context, path string) {
	s := t.changes
	if s == nil {
		return
	}
	p := t.reference(path)
	if p == "" {
		s.overflow = true
		return
	}
	old, seen := s.files[p]
	if !seen && len(s.files) >= maxChanges {
		s.overflow = true
		return
	}
	data, state := t.rt.readCurrent(ctx, p, baselineBytes)
	b := baseline{state: state}
	if state == "available" {
		b.digest = tool.Written(p, data).Digest
		switch {
		case !utf8.Valid(data) || slices.Contains(data, byte(0)):
			b.state = "binary"
		case event.SanitizeText(string(data)) != string(data):
			b.state = "redacted"
		default:
			b.text = string(data)
		}
	}
	if seen && old != b {
		b = baseline{state: "uncertain"}
	}
	s.files[p] = b
}

func (t *toolRuntime) finishChanges(ctx context.Context, written []tool.FileReceipt, failed bool) {
	s := t.changes
	if s == nil {
		return
	}
	post := t.gitState(ctx)
	base := Change{Producer: t.agent.Name, Workspace: workspaceID(t.Workspace()), Node: t.nodeID}
	if info, ok := graph.ExecutionFromContext(ctx); ok {
		base.GraphRun = info.RunID
	}
	count := 0
	emit := func(c Change, text string) {
		if count >= maxChanges {
			s.overflow = true
			return
		}
		count++
		c.Prior = gitLabel(s.prior, c.Path)
		c.Current = gitLabel(post, c.Path)
		ev := event.New(event.ChangeRecorded, "runtime/change", t.runID, t.sessionID, c)
		if c.State == "committed" {
			t.rt.baselines.remember(ev, c, text, t.restoreCheckpoint(ctx, c))
		}
		t.publish(ev)
	}
	for _, r := range written {
		if count >= maxChanges {
			s.overflow = true
			break
		}
		c := base
		c.Path = t.reference(r.Path)
		b, ok := s.files[c.Path]
		if !ok {
			s.overflow = true
			continue
		}
		delete(s.files, c.Path)
		c.From = s.prior[c.Path].from
		c.Before, c.After = b.digest, r.Digest
		c.Kind, c.State = "write", b.state
		switch b.state {
		case "missing":
			c.Kind, c.State = "addition", "committed"
		case "available", "binary", "redacted":
			c.Kind = "edit"
			if b.digest == r.Digest {
				c.Kind = "unchanged"
			}
			if b.state == "available" {
				c.State = "committed"
			}
		}
		if failed {
			c.State = "partial commit"
		} else if c.State == "committed" {
			data, state := t.rt.readCurrent(ctx, c.Path, baselineBytes)
			if state == "available" && tool.Written(c.Path, data).Digest != c.After {
				state = "changed"
			}
			if state != "available" {
				c.State = state
			}
		}
		emit(c, b.text)
		delete(post, c.Path)
		delete(s.prior, c.Path)
	}
	if s.prior != nil && post != nil {
		for _, p := range changedPaths(s.prior, post) {
			entry := post[p]
			c := base
			c.Path, c.Kind, c.State = p, "workspace", "uncertain"
			if entry.from != "" && strings.Contains(entry.xy, "C") {
				c.Kind, c.From = "copy", entry.from
			} else if entry.from != "" {
				c.Kind, c.From = "rename", entry.from
			} else if strings.Contains(entry.xy, "D") {
				c.Kind = "deletion"
			} else if entry.xy == "??" || strings.Contains(entry.xy, "A") {
				c.Kind = "addition"
			}
			emit(c, "")
		}
	}
	if count == 0 {
		s.overflow = true
	}
	if s.overflow || len(s.files) > 0 {
		base.Kind, base.State = "summary", "unavailable or incomplete"
		t.publish(event.New(event.ChangeRecorded, "runtime/change", t.runID, t.sessionID, base))
	}
}

// ReadTurnChange joins successive writes only if every prior sample belongs to
// the same owner and the next observation begins at the exact committed bytes.
func (rt *Runtime) ReadTurnChange(ctx context.Context, viewer string, events []event.Event) (string, string, string) {
	if len(events) == 0 || len(events) > maxChanges {
		return "", "", "incomplete"
	}
	last := events[len(events)-1]
	before, after, state := rt.ReadChange(ctx, viewer, last)
	if state != "available" || len(events) == 1 {
		return before, after, state
	}
	next, _ := ChangeFromEvent(last)
	rt.baselines.mu.Lock()
	defer rt.baselines.mu.Unlock()
	for i := len(events) - 2; i >= 0; i-- {
		ev := events[i]
		c, ok := ChangeFromEvent(ev)
		if !ok || ev.SessionID != last.SessionID || ev.RunID != last.RunID || c.Workspace != next.Workspace || c.GraphRun != next.GraphRun || c.Path != next.Path || c.Producer != next.Producer || c.State != "committed" || c.After != next.Before {
			return "", "", "uncertain"
		}
		found := false
		for _, e := range rt.baselines.entries {
			if e.id == ev.ID && e.session == ev.SessionID && e.run == ev.RunID && e.change == c {
				before = e.text
				found = true
				break
			}
		}
		if !found {
			return "", "", "baseline expired"
		}
		next = c
	}
	return before, after, state
}
