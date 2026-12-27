package uilayout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundledAndOverlay(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	l, err := c.Get("codex")
	if err != nil || l.Root.Type != "column" {
		t.Fatalf("%v %+v", err, l)
	}
	if l.Conversation.MaxWidth == 0 || l.Conversation.ShowGraphEvents || !l.Conversation.AutoCollapseReasoning || !l.Conversation.AutoCollapseTools || l.Conversation.AssistantLineThreshold != 35 || l.Conversation.ToolLineThreshold != 35 || l.Conversation.ReasoningLineThreshold != 35 || l.Conversation.PreviewLines == 0 || l.Responsive.CompactBreakpoint == 0 || !l.Sidebar.Collapsible {
		t.Fatalf("bundled typed defaults missing: %+v", l)
	}
	if _, err := c.Get("compact"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine.yaml"), []byte(`
id: mine
name: Mine
root:
  type: conversation
  grow: 1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := c.Get("mine")
	if err != nil || mine.Root.Type != "conversation" {
		t.Fatalf("%v %+v", err, mine)
	}
}

func TestUnknownNodeTypeIsRejectedWithoutLosingBundledLayout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.yaml")
	if err := os.WriteFile(path, []byte(`
id: codex
root:
  type: mystery
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Get("codex")
	if err != nil || got.Root.Type != "column" {
		t.Fatalf("bundled codex was not retained: %v %+v", err, got)
	}
	diagnostics := c.Diagnostics()
	if len(diagnostics) != 1 || diagnostics[0].Source != path || diagnostics[0].Path != "root.type" {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	if !strings.Contains(diagnostics[0].Message, "mystery") {
		t.Fatalf("diagnostic=%+v", diagnostics[0])
	}
}

func TestOldLayoutGetsTypedDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "old.yaml"), []byte(`
id: old
root:
  type: conversation
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Get("old")
	if err != nil {
		t.Fatal(err)
	}
	if got.Conversation != DefaultConversationOptions() || got.Responsive != DefaultResponsiveOptions() || got.Sidebar != DefaultSidebarOptions() {
		t.Fatalf("defaults=%+v", got)
	}
}

func TestLayoutValidationReportsNestedSourceAndPath(t *testing.T) {
	diagnostics := Validate(Layout{
		ID:   "bad",
		Root: Node{Type: "column", Children: []Node{{Type: "unknown"}}},
	}, "custom/layout.yaml")
	if len(diagnostics) != 1 || diagnostics[0].Source != "custom/layout.yaml" || diagnostics[0].Path != "root.children[0].type" {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
}

func TestMalformedLayoutYAMLIsDiagnostic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(path, []byte("id: [broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := c.Diagnostics()
	if len(diagnostics) != 1 || diagnostics[0].Source != path {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	if _, err := c.Get("codex"); err != nil {
		t.Fatal("bundled codex unavailable after malformed YAML:", err)
	}
}

func TestConversationCollapseValuesAreValidated(t *testing.T) {
	diagnostics := Validate(Layout{
		ID: "bad", Root: Node{Type: "conversation"},
		Conversation: ConversationOptions{AssistantLineThreshold: -1, ToolLineThreshold: -2, ReasoningLineThreshold: -3, PreviewLines: -4},
	}, "bad.yaml")
	if len(diagnostics) != 4 || diagnostics[0].Path != "conversation.assistant_line_threshold" || diagnostics[1].Path != "conversation.tool_line_threshold" || diagnostics[2].Path != "conversation.reasoning_line_threshold" || diagnostics[3].Path != "conversation.preview_lines" {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
}

func TestConversationGraphVisibilityCanBeEnabled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "graph.yaml"), []byte(`
id: graph
conversation:
  show_graph_events: true
root:
  type: conversation
`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := catalog.Get("graph")
	if err != nil || !got.Conversation.ShowGraphEvents {
		t.Fatalf("layout=%+v err=%v", got, err)
	}
}

func TestBundledLayoutsKeepStatusFeedbackVisible(t *testing.T) {
	catalog, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"codex", "compact", "wide", "zen"} {
		layout, err := catalog.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if !hasStatusBar(layout.Root) {
			t.Errorf("bundled layout %q has no statusbar", id)
		}
	}
}

func hasStatusBar(node Node) bool {
	if node.Type == "statusbar" {
		return true
	}
	for _, child := range node.Children {
		if hasStatusBar(child) {
			return true
		}
	}
	return false
}
