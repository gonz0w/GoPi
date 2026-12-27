package planning

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func seedSettledSnapshot(t *testing.T) *Service {
	t.Helper()
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("implement")}); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claimed == nil {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{
		AttemptID: claimed.Attempt.ID,
		Summary:   "implemented",
		Evidence:  []Evidence{{Kind: "test", Content: "passed", URI: "main.go"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordVerification(ctx, agent, VerificationInput{
		TaskID:   claimed.Task.ID,
		Verdict:  VerdictPass,
		Evidence: evidence(),
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGraphSnapshotIncludesSettledClaims(t *testing.T) {
	s := seedSettledSnapshot(t)
	ctx := context.Background()
	snap, err := s.GraphSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Claims) < 1 {
		t.Fatalf("claims=%+v, want at least 1", snap.Claims)
	}
	settled := false
	for _, c := range snap.Claims {
		if c.Settled {
			settled = true
			break
		}
	}
	if !settled {
		t.Fatalf("no settled claim in %+v", snap.Claims)
	}
	open, err := s.ListOpenClaims(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("open claims=%+v, want 0 (snapshot must not use settled_at IS NULL)", open)
	}
}

func TestGraphSnapshotEvidenceURI(t *testing.T) {
	s := seedSettledSnapshot(t)
	snap, err := s.GraphSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found *GraphEvidenceRef
	for i := range snap.Evidence {
		if snap.Evidence[i].URI == "main.go" {
			found = &snap.Evidence[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no evidence with URI main.go in %+v", snap.Evidence)
	}
	encoded, err := json.Marshal(found)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "passed") {
		t.Fatalf("marshaled evidence leaked content: %s", encoded)
	}
}

func TestGraphSnapshotLifecycleShape(t *testing.T) {
	s := seedSettledSnapshot(t)
	snap, err := s.GraphSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Project.ID == "" {
		t.Fatal("empty project id")
	}
	if len(snap.Phases) == 0 {
		t.Fatal("no phases")
	}
	if len(snap.Tasks) == 0 {
		t.Fatal("no tasks")
	}
	if len(snap.Claims) == 0 {
		t.Fatal("no claims")
	}
	if len(snap.Evidence) == 0 {
		t.Fatal("no evidence")
	}
	if len(snap.Journal) == 0 {
		t.Fatal("no journal decisions")
	}
}
