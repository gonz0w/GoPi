package knowledge

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const (
	goldenClaimID    = "claim-1"
	goldenEvidenceID = "ev-1"
	goldenTaskID     = "task-1"
	goldenFile       = "main.go"
)

type fakeCodeSource struct {
	gen     string
	files   []IndexedFile
	symbols []CodeSymbol
}

func (f fakeCodeSource) Generation(context.Context) string { return f.gen }

func (f fakeCodeSource) Files(context.Context) ([]IndexedFile, error) { return f.files, nil }

func (f fakeCodeSource) Symbols(context.Context) ([]CodeSymbol, error) { return f.symbols, nil }

type fakeLifeSource struct {
	snap LifeSnapshot
}

func (f fakeLifeSource) Snapshot(context.Context) (LifeSnapshot, error) { return f.snap, nil }

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	return s
}

func goldenSources() (fakeCodeSource, fakeLifeSource) {
	code := fakeCodeSource{
		gen: "gen-1",
		files: []IndexedFile{
			{Path: goldenFile, Language: "go", Hash: "abc"},
		},
		symbols: []CodeSymbol{
			{Name: "Current", Kind: "function", File: goldenFile, Line: 2},
		},
	}
	life := fakeLifeSource{
		snap: LifeSnapshot{
			ProjectID: "proj-1",
			Milestones: []LifeMilestone{
				{ID: "ms-1", Title: "M1"},
			},
			Phases: []LifePhase{
				{ID: "ph-1", MilestoneID: "ms-1", Title: "P1"},
			},
			Tasks: []LifeTask{
				{ID: goldenTaskID, PhaseID: "ph-1", Title: "Implement", Status: "claimed"},
			},
			Claims: []LifeClaim{
				{ID: goldenClaimID, TaskID: goldenTaskID, AttemptID: "att-1", Settled: true},
			},
			Attempts: []LifeAttempt{
				{ID: "att-1", ClaimID: goldenClaimID, TaskID: goldenTaskID},
			},
			Evidence: []LifeEvidence{
				{ID: goldenEvidenceID, TaskID: goldenTaskID, AttemptID: "att-1", Kind: "test", URI: goldenFile},
			},
		},
	}
	return code, life
}

func hasTriple(t *testing.T, s *Store, subj, pred, obj string) bool {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM triples WHERE s=? AND p=? AND o=?`, subj, pred, obj).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestExtract(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	stats, err := store.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Nodes <= 0 {
		t.Fatalf("nodes=%d, want > 0", stats.Nodes)
	}
	symbolID := goldenFile + "#Current@2"
	if !hasTriple(t, store, NodeID("file", goldenFile), "contains", NodeID("symbol", symbolID)) {
		t.Fatalf("missing file --contains-- symbol for Current in %s", goldenFile)
	}
	if !hasTriple(t, store, NodeID("claim", goldenClaimID), "claims", NodeID("task", goldenTaskID)) {
		t.Fatalf("missing claim --claims-- task")
	}
}

func TestNoBodies(t *testing.T) {
	store := openTestStore(t)
	code := fakeCodeSource{
		files: []IndexedFile{
			{Path: goldenFile, Language: "package main", Hash: "passed-secret-body"},
		},
		symbols: []CodeSymbol{
			{Name: "Current", Kind: "passed-secret-body", File: goldenFile, Line: 2},
		},
	}
	life := fakeLifeSource{
		snap: LifeSnapshot{
			ProjectID: "proj-1",
			Tasks: []LifeTask{
				{ID: goldenTaskID, Title: "Implement"},
			},
			Claims: []LifeClaim{
				{ID: goldenClaimID, TaskID: goldenTaskID},
			},
			Evidence: []LifeEvidence{
				{ID: goldenEvidenceID, TaskID: goldenTaskID, Kind: "test", URI: goldenFile},
			},
		},
	}
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	rows, err := store.db.Query(`SELECT label, attrs FROM nodes`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var label, attrs string
		if err := rows.Scan(&label, &attrs); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(label, "package main") || strings.Contains(attrs, "package main") ||
			strings.Contains(label, "passed-secret-body") || strings.Contains(attrs, "passed-secret-body") {
			t.Fatalf("body leaked into node label=%q attrs=%q", label, attrs)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestNoInventedFileEdge(t *testing.T) {
	store := openTestStore(t)
	code := fakeCodeSource{
		files: []IndexedFile{
			{Path: goldenFile, Language: "go", Hash: "abc"},
		},
	}
	life := fakeLifeSource{
		snap: LifeSnapshot{
			ProjectID: "proj-1",
			Tasks: []LifeTask{
				{ID: goldenTaskID, Title: "Implement"},
			},
			Evidence: []LifeEvidence{
				{ID: goldenEvidenceID, TaskID: goldenTaskID, Kind: "test", URI: ""},
			},
		},
	}
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM triples WHERE p=?`, "uri_file").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("uri_file triples=%d, want 0", n)
	}
}
