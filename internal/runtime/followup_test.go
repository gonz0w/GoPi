package runtime

import (
	"forge/internal/planning"
	"testing"
)

func TestFollowupWaitsForDecision(t *testing.T) {
	for _, k := range []planning.ActionKind{planning.ActionApproveBrief, planning.ActionApproveBacklog, planning.ActionApproveRoadmap, planning.ActionRecordUAT, planning.ActionResolveBlocker} {
		if !waitsForDecision(planning.NextAction{Kind: k}) {
			t.Fatal(k)
		}
	}
	if !waitsForDecision(planning.NextAction{Kind: planning.ActionCreateMilestone, ProposalID: "p"}) || waitsForDecision(planning.NextAction{Kind: planning.ActionClaimTask}) {
		t.Fatal("decision classification")
	}
}
