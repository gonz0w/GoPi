package codeintel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCatalogFilesAndSymbols(t *testing.T) {
	workspace := t.TempDir()
	goPath := filepath.Join(workspace, "main.go")
	src := "package main\nfunc Current() { Helper() }\nfunc Helper() {}\n"
	if err := os.WriteFile(goPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(t.TempDir(), "codeintel.db")
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: indexPath}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	files, err := catalog.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files=%+v", files)
	}
	got := files[0]
	if got.Path != "main.go" {
		t.Fatalf("path=%q", got.Path)
	}
	if got.Language == "" || !strings.Contains(strings.ToLower(got.Language), "go") {
		t.Fatalf("language=%q", got.Language)
	}
	if got.Hash == "" {
		t.Fatal("empty hash")
	}

	symbols, err := catalog.Symbols(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var current *Symbol
	for i := range symbols {
		if symbols[i].Name == "Current" {
			current = &symbols[i]
			break
		}
	}
	if current == nil {
		t.Fatalf("missing Current in symbols=%+v", symbols)
	}
	if current.File != "main.go" {
		t.Fatalf("Current.File=%q", current.File)
	}
	if current.Line <= 0 {
		t.Fatalf("Current.Line=%d", current.Line)
	}
}

func TestCatalogFilesOmitsBody(t *testing.T) {
	workspace := t.TempDir()
	src := "package main\nfunc Current() { Helper() }\nfunc Helper() {}\n"
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	files, err := catalog.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no files")
	}
	if _, ok := reflect.TypeOf(files[0]).FieldByName("Content"); ok {
		t.Fatal("FileMeta has Content field")
	}
	encoded, err := json.Marshal(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "Helper") {
		t.Fatalf("marshaled FileMeta leaked source: %s", encoded)
	}
}

func TestCatalogSymbolsForPath(t *testing.T) {
	workspace := t.TempDir()
	src := "package main\nfunc Current() { Helper() }\nfunc Helper() {}\n"
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	symbols, err := catalog.SymbolsFor(context.Background(), "main.go")
	if err != nil {
		t.Fatal(err)
	}
	var current *Symbol
	for i := range symbols {
		if symbols[i].Name == "Current" {
			current = &symbols[i]
			break
		}
	}
	if current == nil {
		t.Fatalf("missing Current in SymbolsFor=%+v", symbols)
	}
	if current.File != "main.go" {
		t.Fatalf("Current.File=%q", current.File)
	}
	if current.Line <= 0 {
		t.Fatalf("Current.Line=%d", current.Line)
	}
	if _, ok := reflect.TypeOf(Symbol{}).FieldByName("Content"); ok {
		t.Fatal("Symbol has Content field")
	}
	if _, ok := reflect.TypeOf(Symbol{}).FieldByName("Body"); ok {
		t.Fatal("Symbol has Body field")
	}

	var nilCat *Catalog
	got, err := nilCat.SymbolsFor(context.Background(), "main.go")
	if err != nil {
		t.Fatalf("nil catalog error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("nil catalog symbols=%+v", got)
	}
}

func TestCatalogFilesNotOpen(t *testing.T) {
	catalog := Load(t.TempDir())
	files, err := catalog.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("files=%+v", files)
	}
	symbols, err := catalog.Symbols(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 0 {
		t.Fatalf("symbols=%+v", symbols)
	}
}

func TestCatalogFilesSorted(t *testing.T) {
	workspace := t.TempDir()
	for _, name := range []string{"b.go", "a.go"} {
		src := "package p\nfunc " + strings.ToUpper(name[:1]) + "() {}\n"
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	files, err := catalog.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files=%+v", files)
	}
	if files[0].Path != "a.go" || files[1].Path != "b.go" {
		t.Fatalf("unsorted paths=%q,%q", files[0].Path, files[1].Path)
	}
}
