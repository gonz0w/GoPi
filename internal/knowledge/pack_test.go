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
