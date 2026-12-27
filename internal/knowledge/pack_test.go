package knowledge

import (
	"context"
	"strings"
	"testing"
)

func TestPackGoldenPath(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	got, err := store.Pack(context.Background(), PackRequest{
		Query:  "Implement",
		Seeds:  []string{NodeID("task", goldenTaskID)},
		Budget: 4000,
		Hops:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Empty {
		t.Fatalf("Empty=true, want false; text=%q", got.Text)
	}
	if !strings.Contains(got.Text, "Seeds:") || !strings.Contains(got.Text, "task:task-1") {
		t.Fatalf("pack missing Seeds/task:task-1: %q", got.Text)
	}
	if !strings.Contains(got.Text, "--part_of-->") && !strings.Contains(got.Text, "--uri_file-->") && !strings.Contains(got.Text, "--claims-->") {
		t.Fatalf("pack missing relationship line: %q", got.Text)
	}
	if strings.Contains(got.Text, "Repository map:") {
		t.Fatalf("ranked-map heading leaked into pack: %q", got.Text)
	}
	if got.Estimated != (len(got.Text)+3)/4 {
		t.Fatalf("Estimated=%d want %d", got.Estimated, (len(got.Text)+3)/4)
	}
}

func recHasID(ts []tripleRec, id string) bool {
	for _, t := range ts {
		if t.id == id {
			return true
		}
	}
	return false
}

func TestApplyBudgetDropOrder(t *testing.T) {
	seed := NodeID("task", goldenTaskID)
	other := NodeID("file", goldenFile)
	amb := tripleRec{id: "tid-amb", s: other, p: "contains", o: NodeID("symbol", "x")}
	inf := tripleRec{id: "tid-inf", s: other, p: "in_package", o: NodeID("package", "pkg")}
	extNS := tripleRec{id: "tid-ext-ns", s: NodeID("file", "other.go"), p: "contains", o: NodeID("symbol", "y")}
	extSeed := tripleRec{id: "tid-ext-seed", s: seed, p: "part_of", o: NodeID("phase", "ph-1")}
	conf := map[string]Confidence{
		amb.id:     Ambiguous,
		inf.id:     Inferred,
		extNS.id:   Extracted,
		extSeed.id: Extracted,
	}
	seedSet := map[string]struct{}{seed: {}}
	all := []tripleRec{amb, inf, extNS, extSeed}
	// Each remaining triple is 40 tokens (160 bytes).
	render := func(ts []tripleRec) string {
		return strings.Repeat("abcd", 40*len(ts))
	}

	got := applyBudget(all, seedSet, 150, conf, render)
	if recHasID(got, amb.id) {
		t.Fatalf("AMBIGUOUS still present after budget 150: %+v", got)
	}
	if !recHasID(got, inf.id) || !recHasID(got, extNS.id) || !recHasID(got, extSeed.id) {
		t.Fatalf("dropped more than AMBIGUOUS at budget 150: %+v", got)
	}

	got = applyBudget(all, seedSet, 90, conf, render)
	if recHasID(got, amb.id) || recHasID(got, inf.id) {
		t.Fatalf("AMBIGUOUS/INFERRED still present after budget 90: %+v", got)
	}
	if !recHasID(got, extNS.id) || !recHasID(got, extSeed.id) {
		t.Fatalf("EXTRACTED dropped too early at budget 90: %+v", got)
	}

	got = applyBudget(all, seedSet, 50, conf, render)
	if recHasID(got, extNS.id) {
		t.Fatalf("EXTRACTED non-seed still present after budget 50: %+v", got)
	}
	if !recHasID(got, extSeed.id) {
		t.Fatalf("seed-incident EXTRACTED dropped before non-seed at budget 50: %+v", got)
	}

	unlabeled := tripleRec{id: "tid-missing", s: NodeID("file", "z.go"), p: "contains", o: NodeID("symbol", "z")}
	mixed := []tripleRec{amb, unlabeled}
	got = applyBudget(mixed, seedSet, 50, map[string]Confidence{amb.id: Ambiguous}, render)
	if recHasID(got, amb.id) {
		t.Fatal("AMBIGUOUS should drop before missing-confidence EXTRACTED")
	}
	if !recHasID(got, unlabeled.id) {
		t.Fatal("missing confidence should be EXTRACTED and remain at budget 50")
	}
	if _, ok := seedSet[seed]; !ok {
		t.Fatal("applyBudget removed seed from seedSet")
	}
}

func TestPackKeepsSeeds(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	seed := NodeID("task", goldenTaskID)
	got, err := store.Pack(context.Background(), PackRequest{
		Query:  "Implement",
		Seeds:  []string{seed},
		Budget: 1,
		Hops:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Trimmed {
		t.Fatal("Trimmed=false, want true when EXTRACTED triples drop")
	}
	found := false
	for _, id := range got.Seeds {
		if id == seed {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Seeds missing %s: %v", seed, got.Seeds)
	}
	if !strings.Contains(got.Text, seed) {
		t.Fatalf("Seeds section missing %s after EXTRACTED drop: %q", seed, got.Text)
	}
	if !strings.Contains(got.Text, "Seeds:") {
		t.Fatalf("Seeds heading missing after EXTRACTED drop: %q", got.Text)
	}
}

func TestPackEmptyAbstains(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	got, err := store.Pack(context.Background(), PackRequest{
		Query:  "nothing-here",
		Seeds:  []string{NodeID("task", "missing")},
		Budget: 4000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Empty {
		t.Fatalf("Empty=false, want true; text=%q", got.Text)
	}
	if got.Text != "Neighborhood is empty." {
		t.Fatalf("Text=%q, want %q", got.Text, "Neighborhood is empty.")
	}
}

func TestPackEmptyDoesNotDump(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	got, err := store.Pack(context.Background(), PackRequest{
		Query:  "nothing-here",
		Seeds:  []string{NodeID("task", "missing")},
		Budget: 4000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Neighborhood is empty." {
		t.Fatalf("Text=%q, want exact empty stub", got.Text)
	}
	for _, banned := range []string{"Repository map:", "uri_file", "contains", "package main"} {
		if strings.Contains(got.Text, banned) {
			t.Fatalf("empty pack dumped %q: %q", banned, got.Text)
		}
	}
}

func TestPackSharedEvidence(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	makeFile := func(path string) IndexedFile {
		return IndexedFile{Path: path, Language: "go", Facts: []CodeFact{
			{Predicate: "imports", Target: "fmt", Line: 2},
			{Predicate: "calls", Target: "fmt.Print", Line: 4, Indirect: true},
			{Predicate: "calls", Target: "fmt.Print", Line: 5, Indirect: true},
		}}
	}
	a, b := makeFile("a.go"), makeFile("b.go")
	if err := store.Rebuild(ctx, fakeCodeSource{files: []IndexedFile{a, b}}, fakeLifeSource{}); err != nil {
		t.Fatal(err)
	}
	if needed, err := store.NeedsRebuild(ctx); err != nil || needed {
		t.Fatal("missing rebuild marker", err)
	}
	if _, err := store.db.Exec("DELETE FROM graph_features"); err != nil {
		t.Fatal(err)
	}
	if err := store.MaintainCode(ctx, nil, nil, []string{"a.go"}); err != nil {
		t.Fatal(err)
	}
	if needed, err := store.NeedsRebuild(ctx); err != nil || !needed {
		t.Fatal("partial update marked legacy graph current", err)
	}
	req := PackRequest{Seeds: []string{"file:b.go", "reference:go:fmt.Print"}}
	full, err := store.Pack(ctx, req)
	if err != nil || !strings.Contains(full.Text, "b.go:4 AMBIGUOUS") || !strings.Contains(full.Text, "b.go:5 AMBIGUOUS") || strings.Contains(full.Text, "a.go") || !strings.Contains(full.Text, "Paths:") {
		t.Fatal(full.Text, err)
	}
	req.Budget = full.Estimated - 1
	small, err := store.Pack(ctx, req)
	if err != nil || strings.Contains(small.Text, "--calls-->") || strings.Contains(small.Text, "Paths:") || !strings.Contains(small.Text, "--imports-->") {
		t.Fatal(small.Text, err)
	}
	if _, err := store.db.Exec("UPDATE triples SET provenance='invalid' WHERE p='imports'"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pack(ctx, req); err == nil {
		t.Fatal("corrupt provenance accepted")
	}
}

func TestBudgetRetainsPartialTier(t *testing.T) {
	rows := []tripleRec{{id: "a"}, {id: "b"}, {id: "c"}}
	got := applyBudget(rows, nil, 2, nil, func(ts []tripleRec) string { return strings.Repeat("abcd", len(ts)) })
	if len(got) != 2 || got[0].id != "a" || got[1].id != "b" {
		t.Fatalf("expected stable prefix, got %v", got)
	}
}

func TestBoundRepeatedCitations(t *testing.T) {
	g := newGraph()
	g.addNode("file", "a", "a")
	g.addNode("module", "b", "b")
	for line := 1; line <= 100; line++ {
		g.addTriple("file", "a", "imports", "module", "b", citation{Source: "a", Line: line, Confidence: Extracted})
	}
	if got := len(g.triples[TripleID("file:a", "imports", "module:b")].evidence); got != 16 {
		t.Fatalf("citations=%d", got)
	}
}
