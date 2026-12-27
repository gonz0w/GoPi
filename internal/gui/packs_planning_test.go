package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"forge/internal/pack"
	"forge/internal/planning"
)

type planningStub struct {
	planning.API
	backlog              []planning.BacklogItem
	milestones           []planning.Milestone
	updatedBacklog       planning.BacklogItem
	removedBacklogID     string
	reorderedID          string
	reorderedTo          int
	next                 planning.NextAction
	proposal             planning.MilestoneProposal
	nextActor            planning.Actor
	approvedBriefActor   planning.Actor
	approvedBacklog      planning.BacklogApprovalInput
	confirmedProposalID  string
	confirmedActor       planning.Actor
	approvedRoadmapID    string
	approvedRoadmapActor planning.Actor
	openClaims           []planning.Claim
	releasedClaimID      string
	releasedClaimActor   planning.Actor
}

func (s *planningStub) ListBacklog(context.Context) ([]planning.BacklogItem, error) {
	return s.backlog, nil
}

func (s *planningStub) ListMilestones(context.Context) ([]planning.Milestone, error) {
	return s.milestones, nil
}

func (s *planningStub) UpdateBacklog(_ context.Context, item planning.BacklogItem) (planning.BacklogItem, error) {
	s.updatedBacklog = item
	return item, nil
}

func (s *planningStub) RemoveBacklog(_ context.Context, id string) error {
	s.removedBacklogID = id
	return nil
}

func (s *planningStub) ReorderBacklog(_ context.Context, id string, position int) error {
	s.reorderedID = id
	s.reorderedTo = position
	return nil
}

func (s *planningStub) NextAction(_ context.Context, actor planning.Actor) (planning.NextAction, error) {
	s.nextActor = actor
	return s.next, nil
}

func (s *planningStub) ListOpenClaims(context.Context) ([]planning.Claim, error) {
	return s.openClaims, nil
}

func (s *planningStub) ReleaseClaim(_ context.Context, id string, actor planning.Actor) error {
	s.releasedClaimID = id
	s.releasedClaimActor = actor
	return nil
}

func (s *planningStub) GetMilestoneProposal(_ context.Context, id string) (planning.MilestoneProposal, error) {
	if s.proposal.ID == id {
		return s.proposal, nil
	}
	return planning.MilestoneProposal{}, planning.ErrNotFound
}

func (s *planningStub) ApproveBrief(_ context.Context, actor planning.Actor) (planning.Project, error) {
	s.approvedBriefActor = actor
	return planning.Project{}, nil
}

func (s *planningStub) ApproveBacklog(_ context.Context, input planning.BacklogApprovalInput) (planning.BacklogBatch, error) {
	s.approvedBacklog = input
	return planning.BacklogBatch{}, nil
}

func (s *planningStub) ConfirmMilestone(_ context.Context, proposalID string, actor planning.Actor) (planning.Milestone, error) {
	s.confirmedProposalID = proposalID
	s.confirmedActor = actor
	return planning.Milestone{}, nil
}

func (s *planningStub) ApproveRoadmap(_ context.Context, milestoneID string, actor planning.Actor) (planning.Roadmap, error) {
	s.approvedRoadmapID = milestoneID
	s.approvedRoadmapActor = actor
	return planning.Roadmap{}, nil
}

func TestPlanningListDocMapsModels(t *testing.T) {
	now := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	service := &planningStub{
		backlog: []planning.BacklogItem{{
			ID: "bl-1", Title: "Backlog", Notes: "notes", Area: "internal/gui",
			Status: planning.BacklogReady, Position: 3, MilestoneIDs: []string{"m-1"}, CreatedAt: now,
		}},
		milestones: []planning.Milestone{{
			ID: "m-1", Title: "Milestone", Description: "description", DoneWhen: "verified",
			Status: planning.MilestoneExecuting, Position: 2, BacklogItemIDs: []string{"bl-1"}, CreatedAt: now,
		}},
	}
	backlog, err := planningListDoc(context.Background(), service, "backlog")
	if err != nil {
		t.Fatal(err)
	}
	item := backlog.Items[0]
	if item["priority"] != 3 || item["notes"] != "notes" || item["area"] != "internal/gui" || item["status"] != "ready" {
		t.Fatalf("backlog item=%#v", item)
	}
	milestones, err := planningListDoc(context.Background(), service, "milestone")
	if err != nil {
		t.Fatal(err)
	}
	milestone := milestones.Items[0]
	if milestone["priority"] != 2 || milestone["done_when"] != "verified" || milestone["description"] != "description" {
		t.Fatalf("milestone=%#v", milestone)
	}
	if ids := itemStrings(milestone["item_ids"]); len(ids) != 1 || ids[0] != "bl-1" {
		t.Fatalf("item_ids=%v", ids)
	}
}

func TestPlanningSourceDocComposesPendingProposalAndMilestones(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	service := &planningStub{
		next: planning.NextAction{Kind: planning.ActionCreateMilestone, ProposalID: "proposal-1"},
		proposal: planning.MilestoneProposal{
			ID: "proposal-1", Title: "Pending", Description: "review me", DoneWhen: "accepted",
			BacklogItemIDs: []string{"bl-1"}, CreatedAt: now,
		},
		milestones: []planning.Milestone{{
			ID: "m-1", Title: "Previous", Status: planning.MilestoneDone, Position: 1,
		}},
	}

	doc, err := planningSourceDoc(context.Background(), service, pack.Source{
		Entities: []string{"milestone_proposal", "milestone"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 2 {
		t.Fatalf("items=%#v", doc.Items)
	}
	proposal := doc.Items[0]
	if proposal["id"] != "proposal-1" || proposal["status"] != "pending_approval" || proposal["priority"] != 0 {
		t.Fatalf("proposal=%#v", proposal)
	}
	if ids := itemStrings(proposal["item_ids"]); len(ids) != 1 || ids[0] != "bl-1" {
		t.Fatalf("item_ids=%v", ids)
	}
}

func TestPersistPlanningContentAndReorder(t *testing.T) {
	service := &planningStub{}
	before := &pack.ListDoc{Items: []pack.Item{
		{"id": "bl-1", "title": "First", "notes": "keep", "area": "gui", "status": "draft", "priority": 1},
		{"id": "bl-2", "title": "Second", "notes": "", "area": "", "status": "draft", "priority": 2},
		{"id": "bl-3", "title": "Third", "notes": "", "area": "", "status": "draft", "priority": 3},
	}}
	afterSet := cloneListDoc(before)
	afterSet.Set("id", "bl-1", "notes", "changed")
	if _, err := persistPlanningMutation(context.Background(), service, "backlog", before, afterSet); err != nil {
		t.Fatal(err)
	}
	if service.updatedBacklog.ID != "bl-1" || service.updatedBacklog.Status != planning.BacklogDraft || service.updatedBacklog.Notes != "changed" || service.updatedBacklog.Area != "gui" {
		t.Fatalf("updated=%+v", service.updatedBacklog)
	}

	afterReorder := cloneListDoc(before)
	afterReorder.Reorder("id", "bl-3", "priority", -1)
	if _, err := persistPlanningMutation(context.Background(), service, "backlog", before, afterReorder); err != nil {
		t.Fatal(err)
	}
	if service.reorderedID != "bl-3" || service.reorderedTo != 2 {
		t.Fatalf("reordered=%s to %d", service.reorderedID, service.reorderedTo)
	}

	afterRemove := cloneListDoc(before)
	afterRemove.Remove("id", "bl-2")
	if _, err := persistPlanningMutation(context.Background(), service, "backlog", before, afterRemove); err != nil {
		t.Fatal(err)
	}
	if service.removedBacklogID != "bl-2" {
		t.Fatalf("removed=%q", service.removedBacklogID)
	}
}

func TestPersistPlanningRejectsStatusMutation(t *testing.T) {
	service := &planningStub{}
	before := &pack.ListDoc{Items: []pack.Item{{
		"id": "bl-1", "title": "First", "notes": "", "area": "", "status": "draft", "priority": 1,
	}}}
	after := cloneListDoc(before)
	after.Set("id", "bl-1", "status", "ready")
	_, err := persistPlanningMutation(context.Background(), service, "backlog", before, after)
	if err == nil || !strings.Contains(err.Error(), `field "status"`) {
		t.Fatalf("err=%v", err)
	}
	if service.updatedBacklog.ID != "" {
		t.Fatalf("unexpected update=%+v", service.updatedBacklog)
	}
}

func TestPersistPlanningRejectsBacklogAdd(t *testing.T) {
	before := &pack.ListDoc{Items: []pack.Item{}}
	after := &pack.ListDoc{Items: []pack.Item{{
		"id": "bl-1", "title": "First", "status": "draft", "priority": 1,
	}}}
	_, err := persistPlanningMutation(context.Background(), &planningStub{}, "backlog", before, after)
	if err == nil || !strings.Contains(err.Error(), "backlog add is unsupported") {
		t.Fatalf("err=%v", err)
	}
}

func TestPersistPlanningRejectsMilestoneMutations(t *testing.T) {
	before := &pack.ListDoc{Items: []pack.Item{
		{"id": "m-1", "title": "First", "status": "research_pending", "priority": 1},
		{"id": "m-2", "title": "Second", "status": "roadmap_review", "priority": 2},
	}}
	tests := map[string]func(*pack.ListDoc){
		"add": func(doc *pack.ListDoc) {
			doc.Items = append(doc.Items, pack.Item{"id": "m-3", "title": "Third", "priority": 3})
		},
		"update":  func(doc *pack.ListDoc) { doc.Set("id", "m-1", "title", "Changed") },
		"remove":  func(doc *pack.ListDoc) { doc.Remove("id", "m-1") },
		"reorder": func(doc *pack.ListDoc) { doc.Reorder("id", "m-2", "priority", -1) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			service := &planningStub{}
			after := cloneListDoc(before)
			mutate(after)
			_, err := persistPlanningMutation(context.Background(), service, "milestone", before, after)
			if err == nil || !strings.Contains(err.Error(), "milestone mutations are unsupported") {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestApprovePlanningLifecycle(t *testing.T) {
	tests := []struct {
		name  string
		next  planning.NextAction
		check func(*testing.T, *planningStub)
	}{
		{"backlog", planning.NextAction{Kind: planning.ActionApproveBacklog, BatchID: "batch-1"}, func(t *testing.T, service *planningStub) {
			if service.approvedBacklog.BatchID != "batch-1" || service.approvedBacklog.Actor.AgentID != "local-user" {
				t.Fatalf("approval=%+v", service.approvedBacklog)
			}
		}},
		{"milestone", planning.NextAction{Kind: planning.ActionCreateMilestone, ProposalID: "proposal-1"}, func(t *testing.T, service *planningStub) {
			if service.confirmedProposalID != "proposal-1" || service.confirmedActor.AgentID != "local-user" {
				t.Fatalf("proposal=%q actor=%+v", service.confirmedProposalID, service.confirmedActor)
			}
		}},
		{"roadmap", planning.NextAction{Kind: planning.ActionApproveRoadmap, MilestoneID: "milestone-1"}, func(t *testing.T, service *planningStub) {
			if service.approvedRoadmapID != "milestone-1" || service.approvedRoadmapActor.AgentID != "local-user" {
				t.Fatalf("milestone=%q actor=%+v", service.approvedRoadmapID, service.approvedRoadmapActor)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &planningStub{next: test.next}
			kind, err := approvePlanningLifecycle(context.Background(), service, "session-1", []string{string(test.next.Kind)})
			if err != nil {
				t.Fatal(err)
			}
			if kind != test.next.Kind {
				t.Fatalf("kind=%q", kind)
			}
			if service.nextActor != (planning.Actor{AgentID: "local-user", SessionID: "session-1", Human: true}) {
				t.Fatalf("next actor=%+v", service.nextActor)
			}
			test.check(t, service)
		})
	}
}

func TestApprovePlanningLifecycleRejectsInvalidNextAction(t *testing.T) {
	for name, next := range map[string]planning.NextAction{
		"missing backlog batch":        {Kind: planning.ActionApproveBacklog},
		"missing milestone proposal":   {Kind: planning.ActionCreateMilestone},
		"missing roadmap milestone":    {Kind: planning.ActionApproveRoadmap},
		"unsupported lifecycle action": {Kind: planning.ActionDraftBacklog},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := approvePlanningLifecycle(context.Background(), &planningStub{next: next}, "session-1", []string{string(next.Kind)})
			if err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestApprovePlanningLifecycleRejectsUnscopedAction(t *testing.T) {
	service := &planningStub{next: planning.NextAction{Kind: planning.ActionApproveBacklog, BatchID: "batch-1"}}
	_, err := approvePlanningLifecycle(context.Background(), service, "session-1", nil)
	if err == nil || !strings.Contains(err.Error(), "must declare allowed") {
		t.Fatalf("err=%v", err)
	}
}

func TestApprovePlanningLifecycleEnforcesViewScope(t *testing.T) {
	service := &planningStub{next: planning.NextAction{Kind: planning.ActionApproveBacklog, BatchID: "batch-1"}}
	_, err := approvePlanningLifecycle(context.Background(), service, "session-1", []string{string(planning.ActionApproveRoadmap)})
	if err == nil || !strings.Contains(err.Error(), "not allowed by this view") {
		t.Fatalf("err=%v", err)
	}
	if service.approvedBacklog.BatchID != "" {
		t.Fatalf("unexpected approval=%+v", service.approvedBacklog)
	}
}
