package codeintel

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSyntaxFacts(t *testing.T) {
	for _, tc := range []struct{ lang, src, mod string }{
		{"go", "package p\nimport \"fmt\"\nfunc f(){g()} // ignored()", "fmt"},
		{"javascript", "import x from 'pkg'; function f(){g(); 'ignored()'}", "pkg"},
		{"typescript", "import x from 'pkg'; function f(){g()}", "pkg"},
		{"python", "from pkg import thing\ndef f():\n    g()\n", "pkg"},
		{"rust", "use crate::pkg; fn f(){g();}", "crate::pkg"},
		{"c", "#include <stdio.h>\nvoid f(){g();}", "stdio.h"},
		{"elixir", "import Foo\ndef f() do\n g()\nend", "Foo"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			parse := func() []Fact {
				p, err := parseTreeSitter(t.Context(), tc.lang, "example", []byte(tc.src))
				if err != nil {
					t.Fatal(err)
				}
				return p.Facts
			}
			got := parse()
			if len(got) != 2 || got[0].Predicate != "imports" || got[0].Target != tc.mod || got[1].Predicate != "calls" || got[1].Target != "g" || got[1].Caller != "f" || got[1].Line < 1 || !reflect.DeepEqual(parse(), got) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestSyntaxCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := parseTreeSitter(ctx, "go", "a.go", []byte("package a")); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

func TestFactIndexUpgradeAndFallback(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for path, src := range map[string]string{"a.go": "package a\nfunc f(){g()}", "b.zig": "// SearchNeedle\n"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cat := Load(root)
	defer cat.Close()
	t.Setenv("PATH", t.TempDir())
	options := IndexOptions{Path: filepath.Join(t.TempDir(), "cache.db")}
	if err := cat.OpenIndex(ctx, options); err != nil {
		t.Fatal(err)
	}
	if err := cat.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	// Simulate the old cache, retaining matching hash, size and mtime.
	for _, stmt := range []string{"ALTER TABLE files DROP COLUMN facts", "PRAGMA user_version=1"} {
		if _, err := cat.index.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := cat.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cat.OpenIndex(ctx, options); err != nil {
		t.Fatal(err)
	}
	files, err := cat.GraphFiles(ctx)
	if err != nil || len(files) != 2 || len(files[0].Facts) != 1 || files[0].Facts[0].Target != "g" || len(files[1].Facts) != 0 {
		t.Fatalf("files %v err %v", files, err)
	}
	var hits int
	if err := cat.index.db.QueryRow("SELECT COUNT(*) FROM content_fts WHERE content_fts MATCH 'SearchNeedle'").Scan(&hits); err != nil || hits != 1 {
		t.Fatalf("fallback FTS hits %d err %v", hits, err)
	}
}

func TestSyntaxBoundedInput(t *testing.T) {
	src := "package p\n//" + strings.Repeat("a", 70000) + "\nfunc f(){g(\"SECRET\");" + strings.Repeat("x", 300) + "()}"
	got, err := parseTreeSitter(t.Context(), "go", "a.go", []byte(src))
	if err != nil || len(got.Facts) != 1 || got.Facts[0].Target != "g" || got.Facts[0].Line != 3 {
		t.Fatalf("%v %v", got.Facts, err)
	}
}

func TestFactLimits(t *testing.T) {
	src := "package p\nfunc " + strings.Repeat("a", 257) + "(){g()}\nfunc f(){" + strings.Repeat("g();", 4100) + "}"
	p, err := parseTreeSitter(t.Context(), "go", "x.go", []byte(src))
	if err != nil || len(p.Facts) != 4096 || p.Facts[0].Caller != "f" {
		t.Fatalf("unexpected facts: %d %v", len(p.Facts), err)
	}
}
func TestExcludeURLImports(t *testing.T) {
	p, err := parseTreeSitter(t.Context(), "javascript", "x.js", []byte("import 'https://user:dummy@example.invalid/mod'; import '//example.invalid/x'; import '@scope/pkg'"))
	if err != nil || len(p.Facts) != 1 || p.Facts[0].Target != "@scope/pkg" {
		t.Fatalf("unexpected imports: %d %v", len(p.Facts), err)
	}
}
