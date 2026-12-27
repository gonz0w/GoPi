package codeintel

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTreeSitterPolyglotDefinitions(t *testing.T) {
	tests := []struct {
		language string
		path     string
		source   string
		want     []string
	}{
		{language: "go", path: "x.go", source: "package x\nfunc Hello() {}\ntype Thing struct{}\n", want: []string{"Hello", "Thing"}},
		{language: "typescript", path: "x.ts", source: "interface User { id: string }\nexport function load(): User { throw 0 }\n", want: []string{"User", "load"}},
		{language: "javascript", path: "x.js", source: "class Client {}\nfunction load() {}\n", want: []string{"Client", "load"}},
		{language: "rust", path: "x.rs", source: "struct User { id: u64 }\nfn load() {}\n", want: []string{"User", "load"}},
		{language: "elixir", path: "x.ex", source: "defmodule Demo do\n  def hello(name), do: name\nend\n", want: []string{"Demo", "hello"}},
		{language: "c", path: "x.c", source: "struct user { int id; };\nint load(void) { return 0; }\n", want: []string{"user", "load"}},
		{language: "python", path: "x.py", source: "class User:\n    pass\n\ndef load():\n    pass\n", want: []string{"User", "load"}},
	}
	for _, tt := range tests {
		t.Run(tt.language, func(t *testing.T) {
			parsed, err := parseTreeSitter(context.Background(), tt.language, tt.path, []byte(tt.source))
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, symbol := range parsed.Symbols {
				got[symbol.Name] = true
			}
			for _, want := range tt.want {
				if !got[want] {
					t.Fatalf("missing %q in %+v", want, parsed.Symbols)
				}
			}
		})
	}
}

func TestOutlineGo(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.go")
	if err := os.WriteFile(p, []byte("package x\nfunc Hello() {}\ntype T struct{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	syms, err := outlineGo(p)
	if err != nil {
		t.Fatal(err)
	}
	joined := FormatSymbols(syms)
	if !strings.Contains(joined, "Hello") || !strings.Contains(joined, "T") {
		t.Fatal(joined)
	}
}

func TestApplyPatch(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1,3 +1,4 @@\n one\n+1.5\n two\n three\n"
	if _, err := ApplyPatch(dir, diff); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), "1.5") {
		t.Fatal(string(got))
	}
}

func TestApplyPatchRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	diff := "--- a/../../outside\n+++ b/../../outside\n@@ -0,0 +1 @@\n+x\n"
	if _, err := ApplyPatch(dir, diff); err == nil {
		t.Fatal("expected jail")
	}
}

func TestApplyPatchRejectsStaleDeletion(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,1 @@\n-wrong\n two\n"
	if _, err := ApplyPatch(dir, diff); err == nil {
		t.Fatal("expected stale deletion mismatch")
	}
}
