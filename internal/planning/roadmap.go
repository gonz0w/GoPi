package planning

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Service) SaveRoadmap(ctx context.Context, in RoadmapInput) (Roadmap, error) {
	if err := required("milestone_id", in.MilestoneID); err != nil {
		return Roadmap{}, err
	}
	if len(in.Phases) == 0 {
		return Roadmap{}, &ValidationError{Field: "phases", Message: "at least one phase is required"}
	}
	if id, ok, err := existingReceipt(ctx, s.db, "save_roadmap", in.IdempotencyKey); err != nil {
		return Roadmap{}, err
	} else if ok {
		return s.getRoadmap(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Roadmap{}, err
	}
	defer tx.Rollback()
	return s.saveRoadmapTx(ctx, tx, in)
}

func (s *Service) saveRoadmapTx(ctx context.Context, tx *sql.Tx, in RoadmapInput) (Roadmap, error) {
	m, err := milestoneTx(ctx, tx, in.MilestoneID)
	if err != nil {
		return Roadmap{}, err
	}
	if m.Status != MilestoneRoadmapReview {
		return Roadmap{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneRoadmapReview))
	}
	var approved int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM roadmap_versions WHERE milestone_id=? AND approved_at IS NOT NULL`, m.ID).Scan(&approved); err != nil {
		return Roadmap{}, err
	}
	if approved != 0 {
		return Roadmap{}, fmt.Errorf("%w: an approved roadmap cannot be replaced", ErrConflict)
	}
	var version int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM roadmap_versions WHERE milestone_id=?`, m.ID).Scan(&version); err != nil {
		return Roadmap{}, err
	}
	now := s.now()
	roadmap := Roadmap{ID: newID("roadmap"), MilestoneID: m.ID, Version: version, CreatedAt: now}
	if _, err = tx.ExecContext(ctx, `INSERT INTO roadmap_versions(id,milestone_id,version,created_at) VALUES(?,?,?,?)`, roadmap.ID, m.ID, version, timestamp(now)); err != nil {
		return Roadmap{}, err
	}
	for i, p := range in.Phases {
		if err = required("phases.title", p.Title); err != nil {
			return Roadmap{}, err
		}
		phase := Phase{ID: newID("phase"), MilestoneID: m.ID, RoadmapVersion: version, Title: strings.TrimSpace(p.Title), Description: p.Description, Status: PhaseSketch, Position: i + 1, CreatedAt: now, UpdatedAt: now}
		if _, err = tx.ExecContext(ctx, `INSERT INTO phases(id,milestone_id,roadmap_id,roadmap_version,title,description,status,position,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, phase.ID, m.ID, roadmap.ID, version, phase.Title, phase.Description, phase.Status, phase.Position, timestamp(now), timestamp(now)); err != nil {
			return Roadmap{}, err
		}
		roadmap.Phases = append(roadmap.Phases, phase)
	}
	if err = receipt(ctx, tx, "save_roadmap", in.IdempotencyKey, roadmap.ID, now); err == nil {
		err = tx.Commit()
	}
	return roadmap, err
}

func (s *Service) ApproveRoadmap(ctx context.Context, milestoneID string, actor Actor) (Roadmap, error) {
	if err := validLifecycleActor(actor); err != nil {
		return Roadmap{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Roadmap{}, err
	}
	defer tx.Rollback()
	return s.approveRoadmapTx(ctx, tx, milestoneID, actor)
}

func (s *Service) approveRoadmapTx(ctx context.Context, tx *sql.Tx, milestoneID string, actor Actor) (Roadmap, error) {
	m, err := milestoneTx(ctx, tx, milestoneID)
	if err != nil {
		return Roadmap{}, err
	}
	if m.Status != MilestoneRoadmapReview {
		return Roadmap{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneReady))
	}
	var id string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM roadmap_versions WHERE milestone_id=? ORDER BY version DESC LIMIT 1`, m.ID).Scan(&id); err == sql.ErrNoRows {
		return Roadmap{}, fmt.Errorf("%w: no roadmap to approve", ErrConflict)
	}
	if err != nil {
		return Roadmap{}, err
	}
	now := s.now()
	if _, err = tx.ExecContext(ctx, `UPDATE roadmap_versions SET approved_at=? WHERE id=? AND approved_at IS NULL`, timestamp(now), id); err != nil {
		return Roadmap{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE milestones SET status='ready',updated_at=? WHERE id=? AND status='roadmap_review'`, timestamp(now), m.ID)
	if err != nil {
		return Roadmap{}, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return Roadmap{}, fmt.Errorf("%w: milestone changed", ErrConflict)
	}
	if err = journal(ctx, tx, "milestone", m.ID, string(m.Status), string(MilestoneReady), "roadmap approved", &actor, now); err != nil {
		return Roadmap{}, err
	}
	r, err := roadmapTx(ctx, tx, id)
	if err == nil {
		r.ApprovedAt = &now
		err = tx.Commit()
	}
	return r, err
}

func (s *Service) getRoadmap(ctx context.Context, id string) (Roadmap, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Roadmap{}, err
	}
	defer tx.Rollback()
	r, err := roadmapTx(ctx, tx, id)
	if err == nil {
		err = tx.Commit()
	}
	return r, err
}
func roadmapTx(ctx context.Context, tx *sql.Tx, id string) (Roadmap, error) {
	var r Roadmap
	var created string
	var approved sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT id,milestone_id,version,created_at,approved_at FROM roadmap_versions WHERE id=?`, id).Scan(&r.ID, &r.MilestoneID, &r.Version, &created, &approved)
	if err != nil {
		return r, err
	}
	r.CreatedAt, err = parseTimestamp(created)
	if approved.Valid {
		v, e := parseTimestamp(approved.String)
		r.ApprovedAt = &v
		if err == nil {
			err = e
		}
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,milestone_id,roadmap_version,title,description,status,position,created_at,updated_at FROM phases WHERE roadmap_id=? ORDER BY position`, id)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		p, e := scanPhase(rows)
		if e != nil {
			return r, e
		}
		r.Phases = append(r.Phases, p)
	}
	if err == nil {
		err = rows.Err()
	}
	return r, err
}
func scanPhase(row rowScanner) (Phase, error) {
	var p Phase
	var created, updated string
	if err := row.Scan(&p.ID, &p.MilestoneID, &p.RoadmapVersion, &p.Title, &p.Description, &p.Status, &p.Position, &created, &updated); err != nil {
		return p, err
	}
	var err error
	p.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		p.UpdatedAt, err = parseTimestamp(updated)
	}
	return p, err
}

func (s *Service) ListPhases(ctx context.Context, milestoneID string) ([]Phase, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.milestone_id,p.roadmap_version,p.title,p.description,p.status,p.position,p.created_at,p.updated_at FROM phases p JOIN roadmap_versions r ON r.id=p.roadmap_id WHERE p.milestone_id=? AND r.version=(SELECT MAX(version) FROM roadmap_versions WHERE milestone_id=?) ORDER BY p.position,p.id`, milestoneID, milestoneID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Phase{}
	for rows.Next() {
		p, e := scanPhase(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RoadmapDecision refers to a displayed local proposal. Approval covers the
// whole version. A requested edit replaces only one phase description.
type RoadmapDecision struct {
	MilestoneID          string
	Version              int
	Approve              bool
	PhaseID, Description string
}

func (s *Service) ReviewRoadmap(ctx context.Context, actor Actor, d RoadmapDecision) (Roadmap, error) {
	if err := validActor(actor, true); err != nil {
		return Roadmap{}, err
	}
	if actor.SessionID == "" || d.Version <= 0 || d.MilestoneID == "" {
		return Roadmap{}, ErrConflict
	}
	action, err := s.NextAction(ctx, actor)
	if err != nil {
		return Roadmap{}, err
	}
	if action.Kind != ActionApproveRoadmap || action.MilestoneID != d.MilestoneID {
		return Roadmap{}, ErrConflict
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Roadmap{}, err
	}
	defer tx.Rollback()
	m, err := exactActiveMilestoneTx(ctx, tx, d.MilestoneID)
	if err != nil {
		return Roadmap{}, err
	}
	if m.Status != MilestoneRoadmapReview {
		return Roadmap{}, ErrConflict
	}
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM roadmap_versions WHERE milestone_id=? ORDER BY version DESC LIMIT 1`, m.ID).Scan(&id)
	if err != nil {
		return Roadmap{}, err
	}
	current, err := roadmapTx(ctx, tx, id)
	if err != nil {
		return Roadmap{}, err
	}
	if current.Version != d.Version || current.ApprovedAt != nil || len(current.Phases) == 0 {
		return Roadmap{}, ErrConflict
	}
	if d.Approve {
		if d.PhaseID != "" || d.Description != "" {
			return Roadmap{}, ErrConflict
		}
		return s.approveRoadmapTx(ctx, tx, m.ID, actor)
	}
	text := strings.TrimSpace(d.Description)
	if text == "" || len(text) > 4096 {
		return Roadmap{}, &ValidationError{Field: "description", Message: "enter up to 4096 bytes"}
	}
	next := RoadmapInput{MilestoneID: m.ID}
	changed := false
	for _, phase := range current.Phases {
		if phase.ID == d.PhaseID && phase.Description != text {
			phase.Description = text
			changed = true
		}
		next.Phases = append(next.Phases, RoadmapPhase{Title: phase.Title, Description: phase.Description})
	}
	if !changed {
		return Roadmap{}, ErrConflict
	}
	reason := fmt.Sprintf("Proposed revision to phase %s in roadmap v%d", d.PhaseID, d.Version)
	if err = journal(ctx, tx, "milestone", m.ID, string(m.Status), string(m.Status), reason, &actor, s.now()); err != nil {
		return Roadmap{}, err
	}
	return s.saveRoadmapTx(ctx, tx, next)
}
