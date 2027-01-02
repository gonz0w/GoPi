package codeintel

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpanIdentityAndBudget(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	const first = "func (A) Read() string {return \"α\"}"
	const second = "func (B) Read() string {return \"β\"}"
	const src = "package p\n// λ\n" + first + "\n" + second + "\nfunc (A) Same() {}; func (B) Same() {}\nfunc Helper() {}\n"
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c := Load(root)
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.OpenIndex(ctx, IndexOptions{Path: filepath.Join(t.TempDir(), "index")}); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	l := Locator{Catalog: c, Allow: func(string) bool { return true }, SpanAttempt: "claim-1", Editable: func(_ Card, direct bool) bool { return direct }}
	if _, err := l.Locate(ctx, "Read", 500); err != nil {
		t.Fatal(err)
	}
	materialize := func(name string, line, budget int) []Card {
		t.Helper()
		cards, err := l.Materialize(ctx, []Symbol{{File: "main.go", Name: name, Line: line}}, budget)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	get := func(name string, line int) Card {
		t.Helper()
		cards := materialize(name, line, 500)
		if len(cards) != 1 {
			t.Fatalf("cards %v", cards)
		}
		return cards[0]
	}
	neighbor := Symbol{File: "main.go", Name: "Helper"}
	direct := neighbor
	direct.Line = 6
	wantID := get("Helper", 6).SpanID
	if wantID == "" || get("Helper", 0).SpanID != "" {
		t.Fatal("incorrect direct or neighbor eligibility")
	}
	for _, refs := range [][]Symbol{{neighbor, direct}, {direct, neighbor}} {
		cards, err := l.Materialize(ctx, refs, 500)
		if err != nil || len(cards) != 1 || cards[0].SpanID != wantID {
			t.Errorf("order %v: %v, %v", refs, cards, err)
		}
	}
	a, b := get("Read", 3), get("Read", 4)
	if a.SpanID == "" || b.SpanID == "" || a.SpanID == b.SpanID || get("Read", 3).SpanID != a.SpanID {
		t.Fatal(a, b)
	}
	for card, want := range map[Card]string{a: first, b: second} {
		target := card.Target
		if target.Path != path || target.Digest != sha256.Sum256([]byte(src)) || target.Language != "go" || target.NodeType != "method_declaration" || src[target.Start:target.End] != want {
			t.Fatal(target)
		}
		if strings.Contains(card.Text(), root) || strings.Contains(card.Text(), "Digest") {
			t.Fatal(card.Text())
		}
	}
	if len(materialize("Read", 0, 500)) != 0 || get("Same", 5).SpanID != "" {
		t.Fatal("ambiguous selection")
	}
	if len(materialize("Read", 3, (len(a.Text())+3)/4-1)) != 0 {
		t.Fatal("ID exceeded card budget")
	}
	l.SpanAttempt = "claim-2"
	if get("Read", 3).SpanID == a.SpanID {
		t.Fatal("reused ID across attempts")
	}
	if get("", 3).SpanID != "" {
		t.Fatal("diagnostic alone produced an edit target")
	}
	local := func(owner string) Card {
		t.Helper()
		if err := os.WriteFile(path, []byte("package p\nfunc "+owner+"() {\nvar Local = 1\n}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		return get("Local", 3)
	}
	if a, b := local("First"), local("Other"); a.SpanID == "" || b.SpanID == "" || a.Identity == b.Identity {
		t.Fatal("lost enclosing declaration identity")
	}
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	l.Editable = func(Card, bool) bool { return false }
	if card := get("Read", 3); card.SpanID != "" || card.NodeType != "" || card.Target != (SourceSpan{}) {
		t.Fatal(card)
	}
}
