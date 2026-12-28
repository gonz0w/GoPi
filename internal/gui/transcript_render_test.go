package gui

import (
	"strings"
	"testing"
	"time"

	"forge/internal/theme"
	"gioui.org/io/key"
)

func TestMarkdownCacheAndUnicodeMarks(t *testing.T) {
	var cache markdownCache
	source := "λ in internal/gui/main.go:42\n\n```go\nfunc greet() { return \"hello\" } // note\n```"
	p := cache.parts(source)
	if len(p) != 2 || len(p[0].marks) != 1 || len(p[1].marks) != 4 {
		t.Fatalf("%+v", p)
	}
	m := p[0].marks[0]
	if string([]rune(p[0].Text)[m.start:m.end]) != "internal/gui/main.go:42" || m.ref != "internal/gui/main.go:42" {
		t.Fatal(m)
	}
	if &cache.parts(source)[0] != &p[0] || cache.parts("changed")[0].Text != "changed" {
		t.Fatal("cache identity")
	}
	before := cache.next
	cache.parts(strings.Repeat("z", maxCachedMarkdown+1))
	if cache.next != before {
		t.Fatal("oversize source retained")
	}
	if got := markText(markdownPart{Kind: "code", Text: strings.Repeat("if ", 200)}); len(got) != 96 {
		t.Fatal(len(got))
	}
}

func TestCopyKeyboardExcludesBufferedAndOperationalOutput(t *testing.T) {
	a := App{busy: true, blocks: []block{
		{Kind: "assistant", Completed: true, Text: "See pkg/main.go:2\n\n```go\n    return 4\n```"},
		{Kind: "assistant", Text: "buffered"},
		{Kind: "tool", Text: "operational", Completed: true},
	}}
	open := func() { a.onKey(key.Event{Name: "C", Modifiers: key.ModShortcut | key.ModShift}) }
	open()
	if !a.busy || a.pickKind != pickCopy || len(a.pickItems) != 3 {
		t.Fatalf("%+v", a.pickItems)
	}
	a.pickFilter = "file reference"
	a.onKey(key.Event{Name: key.NameReturn})
	if a.clipText != "pkg/main.go:2" || a.focusOwner != focusComposer || a.pickItems != nil {
		t.Fatal("copy path", a.clipText)
	}
	open()
	a.pickFilter = "copy code"
	a.activatePick()
	if a.clipText != "    return 4" {
		t.Fatalf("indentation: %q", a.clipText)
	}
	a.overlay = overlayInput
	open()
	if a.overlay != overlayInput {
		t.Fatal("interrupted input")
	}
	a.hydrate()
	if a.markdown.next != 0 {
		t.Fatal("retained cache across sessions")
	}
}

func TestTurnSummaryRetainsFailuresAndExpands(t *testing.T) {
	now := time.Now()
	a := App{blocks: []block{
		{Kind: "assistant", RunID: "a", Text: "first", Completed: true},
		{Kind: "error", RunID: "a", Text: "denied"},
		{Kind: "assistant", RunID: "a", Text: "last", Completed: true},
	}, activities: []activityItem{
		{Kind: "tool", RunID: "a", Status: "denied", Completed: true, StartedAt: now, CompletedAt: now.Add(time.Second)},
		{Kind: "tool", RunID: "a", Status: "complete", Completed: true, StartedAt: now, CompletedAt: now.Add(2 * time.Second)},
	}, collapsedRuns: map[string]bool{"a": true}, inspectorPick: "stale"}
	indices := a.conversationBlockIndices()
	if len(indices) != 3 || a.turnSummaryAt(indices, 0) || a.turnSummaryAt(indices, 1) || !a.turnSummaryAt(indices, 2) {
		t.Fatal(indices)
	}
	n, tools, status, elapsed := a.turnActivitySummary("a")
	if n != 2 || tools != 2 || status != "denied" || elapsed != 2*time.Second {
		t.Fatal(n, tools, status, elapsed)
	}
	a.openInspectorForRun("a")
	if a.runCollapsed("a") || a.inspectorPick != "" || a.overlay != overlayInspector || len(a.activityRows()) != 3 {
		t.Fatal("missing activity details")
	}
}

func TestTranscriptThemeSurfaces(t *testing.T) {
	cat, err := theme.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"light", "midnight", "default"} {
		th, err := cat.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		a := App{theme: th, pal: newPalette(th)}
		if a.transcriptVisual("assistant").BG.A != 0 || a.transcriptVisual("user").Border.A != 0 || a.transcriptVisual("error") != a.visualFor("error") {
			t.Fatal(name)
		}
	}
}
