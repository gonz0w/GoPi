package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func validateProposal(p MilestoneProposal) error {
	if err := required("title", p.Title); err != nil {
		return err
	}
	if err := required("done_when", p.DoneWhen); err != nil {
		return err
	}
	if len(uniqueStrings(p.BacklogItemIDs)) == 0 {
		return &ValidationError{Field: "backlog_item_ids", Message: "at least one item is required"}
	}
	return nil
}

func (s *Service) ProposeMilestone(ctx context.Context, proposal MilestoneProposal) (MilestoneProposal, error) {
	if err := validateProposal(proposal); err != nil {
		return MilestoneProposal{}, err
	}
	proposal.BacklogItemIDs = uniqueStrings(proposal.BacklogItemIDs)
	proposal.Title, proposal.DoneWhen = strings.TrimSpace(proposal.Title), strings.TrimSpace(proposal.DoneWhen)
	proposal.ID, proposal.ProjectID = "", ""
	proposal.CreatedAt, proposal.ConfirmedAt, proposal.ConfirmedBy, proposal.SupersededAt = time.Time{}, nil, nil, nil
	tx, err := begin(ctx, s.db)
	if err != nil {
		return MilestoneProposal{}, err
	}
	defer tx.Rollback()
	if id, ok, e := existingReceipt(ctx, tx, "propose_milestone", proposal.IdempotencyKey); e != nil {
		return MilestoneProposal{}, e
	} else if ok {
		return milestoneProposal(ctx, tx, id)
	}
	p, err := projectTx(ctx, tx)
	if err != nil {
		return MilestoneProposal{}, err
	}
	if p.Status != ProjectReady {
		return MilestoneProposal{}, transitionError("project", p.ID, string(p.Status), string(ProjectMilestoneActive))
	}
	var active sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT milestone_id FROM active_milestone WHERE slot=1`).Scan(&active); err != nil {
		return MilestoneProposal{}, err
	}
	if active.Valid {
		return MilestoneProposal{}, fmt.Errorf("%w: milestone %q is active", ErrConflict, active.String)
	}
	for _, itemID := range proposal.BacklogItemIDs {
		var status BacklogStatus
		err = tx.QueryRowContext(ctx, `SELECT status FROM backlog_items WHERE id=? AND project_id=?`, itemID, p.ID).Scan(&status)
		if err == sql.ErrNoRows {
			return MilestoneProposal{}, notFound("backlog item", itemID)
		}
		if err != nil {
			return MilestoneProposal{}, err
		}
		if status != BacklogReady {
			return MilestoneProposal{}, fmt.Errorf("%w: backlog item %q is %s, want ready", ErrConflict, itemID, status)
		}
	}
	backlogJSON, err := encodeJSON(proposal.BacklogItemIDs)
	if err != nil {
		return MilestoneProposal{}, err
	}
	now := s.now()
	if _, err = tx.ExecContext(ctx, `UPDATE milestone_proposals SET superseded_at=? WHERE project_id=? AND confirmed_at IS NULL AND superseded_at IS NULL`, timestamp(now), p.ID); err != nil {
		return MilestoneProposal{}, err
	}
	proposal.ID, proposal.ProjectID, proposal.CreatedAt = newID("proposal"), p.ID, now
	_, err = tx.ExecContext(ctx, `INSERT INTO milestone_proposals(id,project_id,title,description,done_when,backlog_item_ids_json,created_at) VALUES(?,?,?,?,?,?,?)`, proposal.ID, p.ID, proposal.Title, proposal.Description, proposal.DoneWhen, backlogJSON, timestamp(now))
	if err == nil {
		err = receipt(ctx, tx, "propose_milestone", proposal.IdempotencyKey, proposal.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return proposal, err
}

func (s *Service) GetMilestoneProposal(ctx context.Context, id string) (MilestoneProposal, error) {
	if err := required("proposal_id", id); err != nil {
		return MilestoneProposal{}, err
	}
	return milestoneProposal(ctx, s.db, id)
}

func (s *Service) ConfirmMilestone(ctx context.Context, proposalID string, actor Actor) (Milestone, error) {
	if err := validLifecycleActor(actor); err != nil {
		return Milestone{}, err
	}
	if err := required("proposal_id", proposalID); err != nil {
		return Milestone{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Milestone{}, err
	}
	defer tx.Rollback()
	proposal, err := milestoneProposal(ctx, tx, proposalID)
	if err != nil {
		return Milestone{}, err
	}
	if proposal.ConfirmedAt != nil {
		return Milestone{}, fmt.Errorf("%w: milestone proposal %q is already confirmed", ErrConflict, proposalID)
	}
	if proposal.SupersededAt != nil {
		return Milestone{}, fmt.Errorf("%w: milestone proposal %q is superseded", ErrConflict, proposalID)
	}
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Milestone{}, err
	}
	if p.ID != proposal.ProjectID {
		return Milestone{}, fmt.Errorf("%w: milestone proposal %q belongs to another project", ErrConflict, proposalID)
	}
	if p.Status != ProjectReady {
		return Milestone{}, transitionError("project", p.ID, string(p.Status), string(ProjectMilestoneActive))
	}
	var active sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT milestone_id FROM active_milestone WHERE slot=1`).Scan(&active); err != nil {
		return Milestone{}, err
	}
	if active.Valid {
		return Milestone{}, fmt.Errorf("%w: milestone %q is active", ErrConflict, active.String)
	}
	for _, itemID := range proposal.BacklogItemIDs {
		var status BacklogStatus
		if err = tx.QueryRowContext(ctx, `SELECT status FROM backlog_items WHERE id=? AND project_id=?`, itemID, p.ID).Scan(&status); err == sql.ErrNoRows {
			return Milestone{}, notFound("backlog item", itemID)
		}
		if err != nil {
			return Milestone{}, err
		}
		if status != BacklogReady {
			return Milestone{}, fmt.Errorf("%w: backlog item %q is %s, want ready", ErrConflict, itemID, status)
		}
	}
	var position int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position),0)+1 FROM milestones WHERE project_id=?`, p.ID).Scan(&position); err != nil {
		return Milestone{}, err
	}
	now := s.now()
	milestone := Milestone{ID: newID("milestone"), ProjectID: p.ID, Title: strings.TrimSpace(proposal.Title), Description: proposal.Description, DoneWhen: strings.TrimSpace(proposal.DoneWhen), Status: MilestoneResearchPending, Position: position, BacklogItemIDs: proposal.BacklogItemIDs, CreatedAt: now, UpdatedAt: now}
	_, err = tx.ExecContext(ctx, `INSERT INTO milestones(id,project_id,title,description,done_when,status,position,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, milestone.ID, p.ID, milestone.Title, milestone.Description, milestone.DoneWhen, milestone.Status, position, timestamp(now), timestamp(now))
	if err != nil {
		return Milestone{}, err
	}
	for _, itemID := range proposal.BacklogItemIDs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO milestone_backlog_items(milestone_id,backlog_item_id) VALUES(?,?)`, milestone.ID, itemID); err != nil {
			return Milestone{}, err
		}
	}
	place, err := tx.ExecContext(ctx, `UPDATE active_milestone SET milestone_id=? WHERE slot=1 AND milestone_id IS NULL`, milestone.ID)
	if err != nil {
		return Milestone{}, err
	}
	n, _ := place.RowsAffected()
	if n != 1 {
		return Milestone{}, fmt.Errorf("%w: another milestone became active", ErrConflict)
	}
	for _, itemID := range proposal.BacklogItemIDs {
		result, e := tx.ExecContext(ctx, `UPDATE backlog_items SET status='committed',updated_at=? WHERE id=? AND status='ready'`, timestamp(now), itemID)
		if e != nil {
			return Milestone{}, e
		}
		n, _ := result.RowsAffected()
		if n != 1 {
			return Milestone{}, fmt.Errorf("%w: backlog item %q changed while creating milestone", ErrConflict, itemID)
		}
		if e = journal(ctx, tx, "backlog", itemID, string(BacklogReady), string(BacklogCommitted), "committed to milestone", &actor, now); e != nil {
			return Milestone{}, e
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE milestone_proposals SET confirmed_at=?,confirmed_run_id=?,confirmed_session_id=?,confirmed_agent_id=?,confirmed_human=? WHERE id=? AND confirmed_at IS NULL AND superseded_at IS NULL`, timestamp(now), actor.RunID, actor.SessionID, actor.AgentID, actor.Human, proposal.ID)
	if err == nil {
		n, e := result.RowsAffected()
		if e != nil {
			err = e
		} else if n != 1 {
			err = fmt.Errorf("%w: milestone proposal %q changed while confirming", ErrConflict, proposal.ID)
		}
	}
	if err == nil {
		err = journal(ctx, tx, "milestone_proposal", proposal.ID, "proposed", "confirmed", "milestone proposal confirmed", &actor, now)
	}
	if err == nil {
		err = journal(ctx, tx, "milestone", milestone.ID, "", string(milestone.Status), "created from confirmed proposal", &actor, now)
	}
	if err == nil {
		err = updateProjectStatus(ctx, tx, p, ProjectMilestoneActive, "milestone activated", &actor, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return milestone, err
}

type proposalQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func milestoneProposal(ctx context.Context, db proposalQuerier, id string) (MilestoneProposal, error) {
	var proposal MilestoneProposal
	var backlogJSON, created string
	var confirmedAt, supersededAt sql.NullString
	var runID, sessionID, agentID sql.NullString
	var human sql.NullBool
	err := db.QueryRowContext(ctx, `SELECT p.id,p.project_id,p.title,p.description,p.done_when,p.backlog_item_ids_json,p.created_at,p.confirmed_at,p.superseded_at,p.confirmed_run_id,p.confirmed_session_id,p.confirmed_agent_id,p.confirmed_human,
		COALESCE((SELECT idempotency_key FROM idempotency_receipts WHERE operation='propose_milestone' AND result_id=p.id ORDER BY created_at,idempotency_key LIMIT 1),'')
		FROM milestone_proposals p WHERE p.id=?`, id).Scan(&proposal.ID, &proposal.ProjectID, &proposal.Title, &proposal.Description, &proposal.DoneWhen, &backlogJSON, &created, &confirmedAt, &supersededAt, &runID, &sessionID, &agentID, &human, &proposal.IdempotencyKey)
	if err == sql.ErrNoRows {
		return MilestoneProposal{}, notFound("milestone proposal", id)
	}
	if err != nil {
		return MilestoneProposal{}, err
	}
	if err = json.Unmarshal([]byte(backlogJSON), &proposal.BacklogItemIDs); err != nil {
		return MilestoneProposal{}, fmt.Errorf("planning: decode milestone proposal backlog: %w", err)
	}
	if proposal.CreatedAt, err = parseTimestamp(created); err != nil {
		return MilestoneProposal{}, err
	}
	if confirmedAt.Valid {
		confirmed, e := parseTimestamp(confirmedAt.String)
		if e != nil {
			return MilestoneProposal{}, e
		}
		proposal.ConfirmedAt = &confirmed
		proposal.ConfirmedBy = &Actor{RunID: runID.String, SessionID: sessionID.String, AgentID: agentID.String, Human: human.Bool}
	}
	if supersededAt.Valid {
		superseded, e := parseTimestamp(supersededAt.String)
		if e != nil {
			return MilestoneProposal{}, e
		}
		proposal.SupersededAt = &superseded
	}
	return proposal, nil
}

func (s *Service) ActiveMilestone(ctx context.Context) (*Milestone, error) {
	var id sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT milestone_id FROM active_milestone WHERE slot=1`).Scan(&id)
	if err != nil {
		return nil, err
	}
	if !id.Valid {
		return nil, nil
	}
	m, err := s.getMilestoneDB(ctx, id.String)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) RecordMilestoneResearch(ctx context.Context, in ResearchInput) (ResearchReport, error) {
	if err := required("milestone_id", in.MilestoneID); err != nil {
		return ResearchReport{}, err
	}
	return s.recordResearch(ctx, in, true)
}

func validateMilestoneResearchState(ctx context.Context, tx *sql.Tx, milestoneID string, complete bool, now time.Time) error {
	var status MilestoneStatus
	err := tx.QueryRowContext(ctx, `SELECT m.status FROM milestones m JOIN active_milestone a ON a.milestone_id=m.id WHERE a.slot=1 AND m.id=?`, milestoneID).Scan(&status)
	if err == sql.ErrNoRows {
		return fmt.Errorf("%w: milestone is not active", ErrConflict)
	}
	if err != nil {
		return err
	}
	var to MilestoneStatus
	if status == MilestoneResearchPending && !complete {
		to = MilestoneResearching
	} else if status == MilestoneResearching && complete {
		to = MilestoneRoadmapReview
	} else {
		return transitionError("milestone", milestoneID, string(status), "record_research")
	}
	result, err := tx.ExecContext(ctx, `UPDATE milestones SET status=?,updated_at=? WHERE id=? AND status=?`, to, timestamp(now), milestoneID, status)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("%w: milestone changed", ErrConflict)
	}
	return journal(ctx, tx, "milestone", milestoneID, string(status), string(to), "milestone research recorded", nil, now)
}

func (s *Service) ListMilestones(ctx context.Context) ([]Milestone, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,project_id,title,description,done_when,status,position,created_at,updated_at FROM milestones ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Milestone{}
	for rows.Next() {
		m, e := scanMilestone(rows)
		if e != nil {
			return nil, e
		}
		m.BacklogItemIDs, e = s.milestoneBacklog(ctx, m.ID)
		if e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func scanMilestone(row rowScanner) (Milestone, error) {
	var m Milestone
	var created, updated string
	if err := row.Scan(&m.ID, &m.ProjectID, &m.Title, &m.Description, &m.DoneWhen, &m.Status, &m.Position, &created, &updated); err != nil {
		return m, err
	}
	var err error
	m.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		m.UpdatedAt, err = parseTimestamp(updated)
	}
	return m, err
}
func (s *Service) getMilestoneDB(ctx context.Context, id string) (Milestone, error) {
	m, err := scanMilestone(s.db.QueryRowContext(ctx, `SELECT id,project_id,title,description,done_when,status,position,created_at,updated_at FROM milestones WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return m, notFound("milestone", id)
	}
	if err == nil {
		m.BacklogItemIDs, err = s.milestoneBacklog(ctx, id)
	}
	return m, err
}
func milestoneTx(ctx context.Context, tx *sql.Tx, id string) (Milestone, error) {
	m, err := scanMilestone(tx.QueryRowContext(ctx, `SELECT id,project_id,title,description,done_when,status,position,created_at,updated_at FROM milestones WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return m, notFound("milestone", id)
	}
	return m, err
}
func (s *Service) milestoneBacklog(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT backlog_item_id FROM milestone_backlog_items WHERE milestone_id=? ORDER BY backlog_item_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		ids = append(ids, v)
	}
	return ids, rows.Err()
}
