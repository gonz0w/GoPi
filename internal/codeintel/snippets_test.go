package codeintel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWholeCardsAndPolicy(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	const src = "package p\nfunc Target() string {\n return \"NeedleOnly\"\n}\nfunc Other(){password := \"fixture\";_ = password}\nfunc URL(){_=\"https://test:dummy@example.invalid\"}\n"
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c := Load(root)
	if err := c.OpenIndex(ctx, IndexOptions{Path: filepath.Join(t.TempDir(), "idx")}); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	l := Locator{Catalog: c, Allow: func(path string) bool { return path == "main.go" }}
	cards, err := l.Locate(ctx, "NeedleOnly", 400)
	if err != nil || len(cards) != 1 || cards[0].Citation != "main.go:2-4" || !strings.Contains(cards[0].Body, "NeedleOnly") {
		t.Fatal(cards, err)
	}
	size := estimatedTextTokens(cards[0].Text())
	if small, err := l.Locate(ctx, "NeedleOnly", size-1); err != nil || len(small) != 0 {
		t.Fatal("partial body returned", err)
	}
	for _, ref := range []Symbol{{File: "main.go", Name: "Other"}, {File: "main.go", Name: "URL"}, {File: "../main.go", Name: "Target"}, {File: "main.go"}} {
		if got, err := l.Materialize(ctx, []Symbol{ref}, 400); err != nil || len(got) != 0 {
			t.Fatal("sensitive or invalid source returned", ref.Name, err)
		}
	}
	path := filepath.Join(root, "main.go")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"deleted", "symlink"} {
		if kind == "symlink" {
			if err := os.WriteFile(filepath.Join(root, "other.go"), []byte(src), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("other.go", path); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := l.Materialize(ctx, []Symbol{{File: "main.go", Name: "Target"}}, 400); err != nil || len(got) > 0 {
			t.Fatal(kind, got, err)
		}
	}
	l.Allow = nil
	if got, err := l.Locate(ctx, "Target", 400); err != nil || len(got) != 0 {
		t.Fatal("missing policy permitted", err)
	}
}
