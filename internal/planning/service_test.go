package planning

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

var (
	agent = Actor{RunID: "run-1", SessionID: "session-1", AgentID: "agent-1"}
	other = Actor{RunID: "run-2", SessionID: "session-2", AgentID: "agent-2"}
	human = Actor{SessionID: "human-session", AgentID: "cam", Human: true}
)

func openTestService(t *testing.T) *Service {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "planning.db"))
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

func TestMigrationAllowsAgentMilestoneConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "planning.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(migrations[0].sql); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO schema_migrations(version,name,applied_at) VALUES(1,'lifecycle authority','2026-08-29T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	const now = "2026-08-29T00:00:00Z"
	if _, err = db.Exec(`
INSERT INTO projects(id,name,status,created_at,updated_at) VALUES('project-existing','Migrated','ready',?,?);
INSERT INTO backlog_batches(id,project_id,status,approved_session_id,approved_agent_id,approved_human,created_at,approved_at)
    VALUES('batch-existing','project-existing','ready','human-session','cam',1,?,?);
INSERT INTO backlog_items(id,project_id,batch_id,title,status,position,created_at,updated_at)
    VALUES('backlog-existing','project-existing','batch-existing','Existing work','ready',1,?,?);
INSERT INTO milestone_proposals(id,project_id,title,done_when,backlog_item_ids_json,created_at)
    VALUES('proposal-existing','project-existing','Existing proposal','verified','["backlog-existing"]',?);
`, now, now, now, now, now, now, now); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	proposal, err := s.GetMilestoneProposal(context.Background(), "proposal-existing")
	if err != nil || proposal.Title != "Existing proposal" || proposal.ConfirmedAt != nil {
		t.Fatalf("proposal=%+v err=%v", proposal, err)
	}
	if _, err = s.ConfirmMilestone(context.Background(), proposal.ID, agent); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetMilestoneProposal(context.Background(), proposal.ID)
	if err != nil || stored.ConfirmedBy == nil || stored.ConfirmedBy.Human {
		t.Fatalf("proposal=%+v err=%v", stored, err)
	}
}

func readyProject(t *testing.T, s *Service, titles ...string) (Project, []BacklogItem) {
	t.Helper()
	ctx := context.Background()
	p, err := s.StartProject(ctx, StartProjectInput{Name: "Example"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.AddQuestion(ctx, QuestionInput{Prompt: "Who uses this?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AnswerQuestion(ctx, AnswerInput{QuestionID: q.ID, Answer: "Operators"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveBrief(ctx, BriefInput{Body: "Build the authority"}); err != nil {
		t.Fatal(err)
	}
	if p, err = s.ApproveBrief(ctx, human); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordResearch(ctx, ResearchInput{Scope: "project", Summary: "SQLite is appropriate", Complete: true, Sources: []Source{{URI: "https://sqlite.org"}}}); err != nil {
		t.Fatal(err)
	}
	items := make([]BacklogItem, len(titles))
	for i, title := range titles {
		items[i] = BacklogItem{Title: title}
	}
	batch, err := s.DraftBacklog(ctx, BacklogDraftInput{Items: items})
	if err != nil {
		t.Fatal(err)
	}
	if batch, err = s.ApproveBacklog(ctx, BacklogApprovalInput{BatchID: batch.ID, Actor: human}); err != nil {
		t.Fatal(err)
	}
	if batch.ApprovedBy == nil || !batch.ApprovedBy.Human {
		t.Fatalf("approved by=%+v, want human actor", batch.ApprovedBy)
	}
	p, err = s.GetProject(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return p, batch.Items
}

func proposedRoadmap(t *testing.T, s *Service, items []BacklogItem, phaseCount int) (Milestone, Roadmap) {
	t.Helper()
	ctx := context.Background()
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	proposal, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "Release", DoneWhen: "validated", BacklogItemIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.ConfirmMilestone(ctx, proposal.ID, human)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordMilestoneResearch(ctx, ResearchInput{MilestoneID: m.ID, Scope: "start", Summary: "research started"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordMilestoneResearch(ctx, ResearchInput{MilestoneID: m.ID, Scope: "complete", Summary: "research complete", Complete: true}); err != nil {
		t.Fatal(err)
	}
	phases := make([]RoadmapPhase, phaseCount)
	for i := range phases {
		phases[i] = RoadmapPhase{Title: string(rune('A' + i))}
	}
	r, err := s.SaveRoadmap(ctx, RoadmapInput{MilestoneID: m.ID, Phases: phases})
	if err != nil {
		t.Fatal(err)
	}
	return m, r
}

func activeWithRoadmap(t *testing.T, s *Service, items []BacklogItem, phaseCount int) (Milestone, []Phase) {
	t.Helper()
	m, r := proposedRoadmap(t, s, items, phaseCount)
	if _, err := s.ApproveRoadmap(t.Context(), m.ID, human); err != nil {
		t.Fatal(err)
	}
	return m, r.Phases
}

func TestOpenSQLiteSecurityAndMigrations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "authority.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var fk, busy, migrationsCount int
	var mode string
	if err = s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&migrationsCount); err != nil {
		t.Fatal(err)
	}
	if fk != 1 || busy < 5000 || mode != "wal" || migrationsCount != len(migrations) {
		t.Fatalf("fk=%d busy=%d mode=%s migrations=%d", fk, busy, mode, migrationsCount)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

func TestMilestoneProposalPersistenceIdempotencyAndConfirmation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "planning.db")
	ctx := context.Background()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, items := readyProject(t, s, "Included", "Still ready")
	first, err := s.ProposeMilestone(ctx, MilestoneProposal{
		Title:          " First ",
		Description:    "persisted",
		DoneWhen:       " exact ",
		BacklogItemIDs: []string{items[0].ID},
		IdempotencyKey: "proposal-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || first.ProjectID != p.ID || first.CreatedAt.IsZero() || first.Title != "First" || first.DoneWhen != "exact" {
		t.Fatalf("proposal=%+v", first)
	}
	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionCreateMilestone || action.ProposalID != first.ID {
		t.Fatalf("action=%+v err=%v", action, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stored, err := s.GetMilestoneProposal(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ProjectID != first.ProjectID || stored.Title != first.Title || stored.Description != first.Description || stored.DoneWhen != first.DoneWhen || len(stored.BacklogItemIDs) != 1 || stored.BacklogItemIDs[0] != items[0].ID || stored.IdempotencyKey != "proposal-key" {
		t.Fatalf("stored=%+v, want=%+v", stored, first)
	}
	repeated, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "different", DoneWhen: "different", BacklogItemIDs: []string{items[1].ID}, IdempotencyKey: "proposal-key"})
	if err != nil || repeated.ID != first.ID || repeated.Title != first.Title || repeated.BacklogItemIDs[0] != items[0].ID {
		t.Fatalf("idempotent proposal=%+v err=%v", repeated, err)
	}

	current, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "Current", DoneWhen: "confirmed", BacklogItemIDs: []string{items[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	stored, err = s.GetMilestoneProposal(ctx, first.ID)
	if err != nil || stored.SupersededAt == nil {
		t.Fatalf("superseded proposal=%+v err=%v", stored, err)
	}
	action, err = s.NextAction(ctx, agent)
	if err != nil || action.ProposalID != current.ID {
		t.Fatalf("current action=%+v err=%v", action, err)
	}
	if _, err = s.ConfirmMilestone(ctx, first.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("confirmed superseded proposal: %v", err)
	}
	milestone, err := s.ConfirmMilestone(ctx, current.ID, agent)
	if err != nil {
		t.Fatal(err)
	}
	if len(milestone.BacklogItemIDs) != 1 || milestone.BacklogItemIDs[0] != items[0].ID {
		t.Fatalf("milestone scope=%v", milestone.BacklogItemIDs)
	}
	confirmed, err := s.GetMilestoneProposal(ctx, current.ID)
	if err != nil || confirmed.ConfirmedAt == nil || confirmed.ConfirmedBy == nil || confirmed.ConfirmedBy.Human || confirmed.ConfirmedBy.AgentID != agent.AgentID {
		t.Fatalf("confirmed proposal=%+v err=%v", confirmed, err)
	}
	if _, err = s.ConfirmMilestone(ctx, current.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("repeat confirmation: %v", err)
	}
	backlog, err := s.ListBacklog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if backlog[0].Status != BacklogCommitted || backlog[1].Status != BacklogReady {
		t.Fatalf("backlog scope=%+v", backlog)
	}
}

func TestConfirmMilestoneRevalidatesReadyScopeAtomically(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Changed")
	proposal, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "Release", DoneWhen: "done", BacklogItemIDs: []string{items[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE backlog_items SET status='deferred' WHERE id=?`, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmMilestone(ctx, proposal.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("confirmation with changed scope: %v", err)
	}
	stored, err := s.GetMilestoneProposal(ctx, proposal.ID)
	if err != nil || stored.ConfirmedAt != nil {
		t.Fatalf("proposal after rollback=%+v err=%v", stored, err)
	}
	var milestones int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM milestones`).Scan(&milestones); err != nil {
		t.Fatal(err)
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || milestones != 0 || active != nil {
		t.Fatalf("milestones=%d active=%+v err=%v", milestones, active, err)
	}
}

func TestProjectTransitionsAndGenericStatusGate(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	if _, err := s.ApproveBrief(ctx, human); !IsNotFound(err) {
		t.Fatalf("approve before project: %v", err)
	}
	_, items := readyProject(t, s, "One")
	stored := items[0]
	stored.Status = BacklogDelivered
	if _, err := s.UpdateBacklog(ctx, stored); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("generic status update: %v", err)
	}
}

func TestLifecycleReviewTransitionsAcceptOperationalAgents(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()

	p, err := s.StartProject(ctx, StartProjectInput{Name: "Autonomous reviews"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveBrief(ctx, BriefInput{Body: "Advance reviewed artifacts automatically"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApproveBrief(ctx, agent); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordResearch(ctx, ResearchInput{Scope: "project", Summary: "complete", Complete: true}); err != nil {
		t.Fatal(err)
	}
	batch, err := s.DraftBacklog(ctx, BacklogDraftInput{Items: []BacklogItem{{Title: "Feature"}}})
	if err != nil {
		t.Fatal(err)
	}
	batch, err = s.ApproveBacklog(ctx, BacklogApprovalInput{BatchID: batch.ID, Actor: agent})
	if err != nil {
		t.Fatal(err)
	}
	if batch.ApprovedBy == nil || batch.ApprovedBy.Human || batch.ApprovedBy.AgentID != agent.AgentID {
		t.Fatalf("approved by=%+v, want %+v", batch.ApprovedBy, agent)
	}

	proposal, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "Release", DoneWhen: "validated", BacklogItemIDs: []string{batch.Items[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	milestone, err := s.ConfirmMilestone(ctx, proposal.ID, agent)
	if err != nil {
		t.Fatal(err)
	}
	var agentCreationTransitions int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM transition_journal WHERE human=0 AND agent_id=? AND ((entity_type='milestone' AND entity_id=? AND reason='created from confirmed proposal') OR (entity_type='project' AND entity_id=? AND reason='milestone activated') OR (entity_type='backlog' AND entity_id=? AND reason='committed to milestone'))`, agent.AgentID, milestone.ID, p.ID, batch.Items[0].ID).Scan(&agentCreationTransitions); err != nil {
		t.Fatal(err)
	}
	if agentCreationTransitions != 3 {
		t.Fatalf("agent creation transitions=%d, want 3", agentCreationTransitions)
	}

	if _, err = s.RecordMilestoneResearch(ctx, ResearchInput{MilestoneID: milestone.ID, Scope: "start", Summary: "started"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordMilestoneResearch(ctx, ResearchInput{MilestoneID: milestone.ID, Scope: "complete", Summary: "complete", Complete: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveRoadmap(ctx, RoadmapInput{MilestoneID: milestone.ID, Phases: []RoadmapPhase{{Title: "Build"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApproveRoadmap(ctx, milestone.ID, agent); err != nil {
		t.Fatal(err)
	}
}

func TestOneActiveMilestoneConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "planning.db")
	s1, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	_, items := readyProject(t, s1, "One", "Two")
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, s := range []*Service{s1, s2} {
		wg.Add(1)
		go func(i int, s *Service) {
			defer wg.Done()
			<-start
			proposal, err := s.ProposeMilestone(context.Background(), MilestoneProposal{Title: "M", DoneWhen: "done", BacklogItemIDs: []string{items[i].ID}})
			if err == nil {
				_, err = s.ConfirmMilestone(context.Background(), proposal.ID, human)
			}
			results <- err
		}(i, s)
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("successful creates=%d", success)
	}
	active, err := s1.ActiveMilestone(context.Background())
	if err != nil || active == nil {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	var linked int
	if err = s1.db.QueryRow(`SELECT count(*) FROM milestone_backlog_items WHERE milestone_id=?`, active.ID).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 1 {
		t.Fatalf("active milestone links=%d", linked)
	}
}

func TestReviewRoadmapRevision(t *testing.T) {
	s := openTestService(t)
	ctx := t.Context()
	_, items := readyProject(t, s, "Task")
	m, r := proposedRoadmap(t, s, items, 2)
	edit := RoadmapDecision{MilestoneID: m.ID, Version: r.Version, PhaseID: r.Phases[1].ID, Description: "First check the baseline."}
	approve := RoadmapDecision{MilestoneID: m.ID, Version: r.Version, Approve: true}
	if _, err := s.ReviewRoadmap(ctx, agent, approve); err == nil {
		t.Fatal("non-human approval")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ReviewRoadmap(cancelled, human, edit); err == nil {
		t.Fatal("accepted cancellation")
	}
	updated, err := s.ReviewRoadmap(ctx, human, edit)
	if err != nil || updated.Version != 2 || updated.ApprovedAt != nil || updated.Phases[0].Description != "" || updated.Phases[1].Description != edit.Description {
		t.Fatal(updated, err)
	}
	if _, err = s.ReviewRoadmap(ctx, human, approve); !errors.Is(err, ErrConflict) {
		t.Fatal("stale approval", err)
	}
	edit.Version = 2
	edit.Description = "Different"
	if _, err = s.ReviewRoadmap(ctx, human, edit); !errors.Is(err, ErrConflict) {
		t.Fatal("stale phase", err)
	}
	phases, err := s.ListPhases(ctx, m.ID)
	if err != nil || len(phases) != 2 || phases[1].ID != updated.Phases[1].ID {
		t.Fatal(phases, err)
	}
	approve.Version = 2
	accepted, err := s.ReviewRoadmap(ctx, human, approve)
	if err != nil || accepted.ApprovedAt == nil || accepted.Version != 2 {
		t.Fatal(accepted, err)
	}
	if _, err = s.ReviewRoadmap(ctx, human, approve); err == nil {
		t.Fatal("duplicate decision")
	}
	action, err := s.NextAction(ctx, human)
	if err != nil || action.Kind != ActionPlanNextPhase {
		t.Fatal(action, err)
	}
}
