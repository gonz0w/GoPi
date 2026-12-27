package knowledge

import (
	"context"
	"testing"
)

func TestPathTaskFile(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	got, err := store.Path(context.Background(), NodeID("claim", goldenClaimID), NodeID("file", goldenFile), 4)
	if err != nil {
		t.Fatal(err)
	}
	var hasURI, hasTask bool
	for _, h := range got.Hops {
		if h.P == "uri_file" {
			hasURI = true
		}
		if h.P == "about_task" || h.P == "on_attempt" {
			hasTask = true
		}
	}
	if !hasURI || !hasTask {
		t.Fatalf("hops=%v want uri_file and about_task|on_attempt", got.Hops)
	}
}

func TestPathClaimEvidence(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	got, err := store.Path(context.Background(), NodeID("claim", goldenClaimID), NodeID("evidence", goldenEvidenceID), 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hops) < 1 {
		t.Fatalf("hops=%d, want >= 1", len(got.Hops))
	}
	for _, h := range got.Hops {
		if !AllowedPredicate(h.P) {
			t.Fatalf("hop predicate %q is not allowlisted", h.P)
		}
	}
}

func TestPathFromEqualsTo(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	id := NodeID("claim", goldenClaimID)
	got, err := store.Path(context.Background(), id, id, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hops) != 0 {
		t.Fatalf("hops=%v, want empty when from == to", got.Hops)
	}
}

func TestNeighborhoodUniqueIDs(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	if err := store.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	seed := NodeID("task", goldenTaskID)
	got, err := store.Neighborhood(context.Background(), seed, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("neighborhood empty, want seed at depth 0")
	}
	seen := map[string]int{}
	hasSeed := false
	for _, n := range got {
		if n.ID == "" {
			t.Fatal("empty neighbor id")
		}
		if prev, ok := seen[n.ID]; ok {
			t.Fatalf("duplicate neighbor id %q at depths %d and %d", n.ID, prev, n.Depth)
		}
		seen[n.ID] = n.Depth
		if n.ID == seed && n.Depth == 0 {
			hasSeed = true
		}
	}
	if !hasSeed {
		t.Fatalf("missing seed %q at depth 0 in %v", seed, got)
	}
}
