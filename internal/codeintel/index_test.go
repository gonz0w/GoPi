package codeintel

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentIndexReconcilesWorkspace(t *testing.T) {
	workspace := t.TempDir()
	goPath := filepath.Join(workspace, "main.go")
	pythonPath := filepath.Join(workspace, "worker.py")
	if err := os.WriteFile(goPath, []byte("package main\nfunc Current() { Helper() }\nfunc Helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pythonPath, []byte("class Worker:\n    pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	indexPath := filepath.Join(t.TempDir(), "codeintel.db")
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: indexPath}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	mapText := catalog.Map(workspace, 80)
	for _, want := range []string{"main.go", "func Current", "worker.py", "class Worker"} {
		if !strings.Contains(mapText, want) {
			t.Fatalf("map missing %q:\n%s", want, mapText)
		}
	}
	if symbols := catalog.FindSymbol(workspace, "Helper"); len(symbols) != 1 || symbols[0].File != "main.go" {
		t.Fatalf("symbols=%+v", symbols)
	}
	var ftsMatches int
	if err := catalog.index.db.QueryRow("SELECT count(*) FROM content_fts WHERE content_fts MATCH 'Helper'").Scan(&ftsMatches); err != nil {
		t.Fatal(err)
	}
	if ftsMatches != 1 {
		t.Fatalf("fts matches=%d", ftsMatches)
	}
	var indexedAt int64
	if err := catalog.index.db.QueryRow("SELECT indexed_at FROM files WHERE path='main.go'").Scan(&indexedAt); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	var unchangedAt int64
	if err := catalog.index.db.QueryRow("SELECT indexed_at FROM files WHERE path='main.go'").Scan(&unchangedAt); err != nil {
		t.Fatal(err)
	}
	if unchangedAt != indexedAt {
		t.Fatalf("unchanged file was reindexed: %d != %d", unchangedAt, indexedAt)
	}

	if err := os.WriteFile(goPath, []byte("package main\nfunc Replacement() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pythonPath); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := catalog.FindSymbol(workspace, "Helper"); len(got) != 0 {
		t.Fatalf("stale symbol=%+v", got)
	}
	if got := catalog.FindSymbol(workspace, "Replacement"); len(got) != 1 {
		t.Fatalf("replacement symbol=%+v", got)
	}
	if strings.Contains(catalog.Map(workspace, 80), "worker.py") {
		t.Fatal("deleted file remained in map")
	}

	if err := catalog.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := Load(workspace)
	if err := reopened.OpenIndex(context.Background(), IndexOptions{Path: indexPath}); err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := reopened.FindSymbol(workspace, "Replacement"); len(got) != 1 || got[0].File != "main.go" {
		t.Fatalf("reopened symbols=%+v", got)
	}
}

func TestDirtyPathsRefreshImmediatelyAndExternalEditsAreThrottled(t *testing.T) {
	workspace := t.TempDir()
	file := filepath.Join(workspace, "main.go")
	if err := os.WriteFile(file, []byte("package p\nfunc Before() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{
		Path: filepath.Join(t.TempDir(), "index.db"), ExternalSweepInterval: time.Minute,
	}); err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	catalog.index.now = func() time.Time { return now }
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	firstGeneration := catalog.Generation(context.Background())

	if err := os.WriteFile(file, []byte("package p\nfunc Managed() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := catalog.MarkDirty(file); err != nil {
		t.Fatal(err)
	}
	if got := catalog.FindSymbol(workspace, "Managed"); len(got) != 1 {
		t.Fatalf("managed symbol=%+v", got)
	}
	if generation := catalog.Generation(context.Background()); generation == firstGeneration {
		t.Fatal("generation did not change after managed edit")
	}

	if err := os.WriteFile(file, []byte("package p\nfunc External() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := catalog.FindSymbol(workspace, "External"); len(got) != 0 {
		t.Fatalf("external edit bypassed sweep throttle: %+v", got)
	}
	now = now.Add(2 * time.Minute)
	if got := catalog.FindSymbol(workspace, "External"); len(got) != 1 {
		t.Fatalf("external symbol after sweep=%+v", got)
	}
}

func TestReferenceEdgesPreferScopedDefinitionsAndPreserveAmbiguity(t *testing.T) {
	files := map[string]*rankedFile{
		"app/caller.go": {path: "app/caller.go", language: "go", refs: []string{"Shared"}},
		"app/local.go":  {path: "app/local.go", language: "go"},
		"other/far.go":  {path: "other/far.go", language: "go"},
		"app/shared.py": {path: "app/shared.py", language: "python"},
	}
	definitions := map[string]map[string]struct{}{
		"Shared": {"app/local.go": {}, "other/far.go": {}, "app/shared.py": {}},
	}
	edges, budgets := buildReferenceEdges(files, definitions)
	if budgets["app/caller.go"] != 1 || len(edges["app/caller.go"]) != 1 {
		t.Fatalf("edges=%+v budgets=%+v", edges, budgets)
	}
	if got := edges["app/caller.go"]["app/local.go"]; math.Abs(got-0.8) > 0.0001 {
		t.Fatalf("local edge weight=%f", got)
	}

	files["root.go"] = &rankedFile{path: "root.go", language: "go", refs: []string{"Shared"}}
	edges, budgets = buildReferenceEdges(files, definitions)
	resolved := edges["root.go"]["app/local.go"] + edges["root.go"]["other/far.go"]
	if budgets["root.go"] != 1 || resolved >= 0.25 {
		t.Fatalf("ambiguous confidence was normalized: edges=%+v budget=%v", edges["root.go"], budgets["root.go"])
	}
}

func TestRepositorySnapshotRecordsIdentityAndPaths(t *testing.T) {
	snapshot := NewRepositorySnapshot("Repository map:\na.go\n  func A\n\nRelevant excerpts:\nb.go:4:needle\n", "sha256:index")
	if snapshot.Hash == "" || snapshot.EstimatedTokens == 0 || snapshot.IndexGeneration != "sha256:index" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	if strings.Join(snapshot.SelectedPaths, ",") != "a.go,b.go" {
		t.Fatalf("selected paths=%v", snapshot.SelectedPaths)
	}
}

func BenchmarkIndexRefreshAndRank(b *testing.B) {
	workspace := b.TempDir()
	for file := 0; file < 200; file++ {
		content := fmt.Sprintf("package bench\nfunc Symbol%d() { Symbol0() }\n", file)
		if err := os.WriteFile(filepath.Join(workspace, fmt.Sprintf("file_%03d.go", file)), []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(b.TempDir(), "index.db")}); err != nil {
		b.Fatal(err)
	}
	defer catalog.Close()
	if err := catalog.Refresh(context.Background()); err != nil {
		b.Fatal(err)
	}
	b.Run("unchanged_refresh", func(b *testing.B) {
		for range b.N {
			if err := catalog.Refresh(context.Background()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ranked_map", func(b *testing.B) {
		for range b.N {
			_ = catalog.RepositoryMap(context.Background(), MapOptions{Query: "change Symbol0", MaxTokens: 4000})
		}
	})
}

func TestIndexSkipsExcludedDirectories(t *testing.T) {
	workspace := t.TempDir()
	hidden := []struct {
		dir, file, body string
	}{
		{"node_modules/pkg", "index.js", "function Hidden() {}\n"},
		{"__pycache__", "mod.py", "def hidden():\n    pass\n"},
		{".venv/lib", "site.py", "def hidden():\n    pass\n"},
	}
	for _, item := range hidden {
		dir := filepath.Join(workspace, item.dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, item.file), []byte(item.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := catalog.FindSymbol(workspace, "Hidden"); len(got) != 0 {
		t.Fatalf("excluded symbol=%+v", got)
	}
	if got := catalog.FindSymbol(workspace, "hidden"); len(got) != 0 {
		t.Fatalf("excluded symbol=%+v", got)
	}
}

func TestRepositoryMapRanksReferencesAndQueryMatches(t *testing.T) {
	workspace := t.TempDir()
	files := map[string]string{
		"hub.go":    "package p\nfunc Hub() {}\n",
		"left.go":   "package p\nfunc Left() { Hub() }\n",
		"right.go":  "package p\nfunc Right() { Hub() }\n",
		"orphan.go": "package p\nfunc OrphanWorker() {}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()

	central := catalog.RepositoryMap(context.Background(), MapOptions{MaxLines: 20})
	if !strings.HasPrefix(central, "hub.go\n") {
		t.Fatalf("central map not graph-ranked:\n%s", central)
	}
	personalized := catalog.RepositoryMap(context.Background(), MapOptions{Query: "change orphan worker", MaxLines: 20})
	if !strings.HasPrefix(personalized, "orphan.go\n") {
		t.Fatalf("personalized map not query-ranked:\n%s", personalized)
	}
	budgeted := catalog.RepositoryMap(context.Background(), MapOptions{Query: "hub", MaxLines: 20, MaxTokens: 8})
	if estimatedTextTokens(budgeted) > 8 {
		t.Fatalf("map exceeds token budget (%d):\n%s", estimatedTextTokens(budgeted), budgeted)
	}
}

func TestIndexedSearchAndContextRespectLimits(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "service.go"), []byte("package service\nfunc LoadAccount() {\n    // account lookup needle\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	matches, err := catalog.Search(context.Background(), "account lookup", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Path != "service.go" || matches[0].Line != 3 {
		t.Fatalf("matches=%+v", matches)
	}
	contextText := catalog.Context(context.Background(), "fix account lookup", 40)
	if !strings.Contains(contextText, "service.go") || estimatedTextTokens(contextText) > 40 {
		t.Fatalf("context (%d tokens):\n%s", estimatedTextTokens(contextText), contextText)
	}
}

func TestRefreshPreservedMetadata(t *testing.T) {
	for _, mode := range []string{"in place", "atomic", "dirty at sweep"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			path := filepath.Join(root, "x.go")
			write := func(path, name string) {
				if err := os.WriteFile(path, []byte("package p\nfunc "+name+"(){}\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write(path, "OldQuota")
			c := Load(root)
			options := IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}
			if err := c.OpenIndex(ctx, options); err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			generation := c.Generation(ctx)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			target := path
			if mode == "atomic" {
				target = path + ".tmp"
			}
			write(target, "NewQuota")
			if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if target != path {
				if err := os.Rename(target, path); err != nil {
					t.Fatal(err)
				}
			}
			after, err := os.Stat(path)
			if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
				t.Fatal("fixture did not preserve metadata")
			}
			if mode == "dirty at sweep" {
				if err := c.MarkDirty(path); err != nil {
					t.Fatal(err)
				}
				c.index.lastFullSweep = time.Time{}
			} else if err := c.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			fresh := c.Generation(ctx)
			if fresh == "" || fresh == generation {
				t.Fatal("generation did not change")
			}
			for _, reopen := range []bool{false, true} {
				if reopen {
					if err := c.Close(); err != nil {
						t.Fatal(err)
					}
					if err := c.OpenIndex(ctx, options); err != nil {
						t.Fatal(err)
					}
				}
				if c.Generation(ctx) != fresh || len(c.FindSymbol(root, "OldQuota")) != 0 || len(c.FindSymbol(root, "NewQuota")) != 1 {
					t.Fatal("stale symbol or generation")
				}
				for term, want := range map[string]int{"OldQuota": 0, "NewQuota": 1} {
					hits, err := c.Search(ctx, term, 5)
					if err != nil || len(hits) != want {
						t.Fatal(term, hits, err)
					}
				}
				l := Locator{Catalog: c, Allow: func(path string) bool { return path == "x.go" }}
				cards, err := l.Locate(ctx, "NewQuota", 200)
				if err != nil || len(cards) != 1 || cards[0].Citation != "x.go:2-2" || cards[0].Symbol.Name != "NewQuota" {
					t.Fatal(cards, err)
				}
			}
		})
	}
}

func TestExplicitRefreshSkipsIneligibleFiles(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "private.go")
	for path, src := range map[string]string{
		outside:                          "package p\nfunc Private(){}",
		filepath.Join(root, "large.go"):  "package p\nfunc Large(){}" + strings.Repeat(" ", 100),
		filepath.Join(root, "binary.go"): "package p\nfunc Binary(){}\x00",
	} {
		if err := os.WriteFile(path, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "alias.go")); err != nil {
		t.Fatal(err)
	}
	c := Load(root)
	if err := c.OpenIndex(t.Context(), IndexOptions{Path: filepath.Join(t.TempDir(), "i.db"), MaxFileBytes: 64}); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	files, err := c.index.knownFiles(t.Context())
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
