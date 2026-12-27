package planning

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Service) DraftBacklog(ctx context.Context, in BacklogDraftInput) (BacklogBatch, error) {
	if len(in.Items) == 0 {
		return BacklogBatch{}, &ValidationError{Field: "items", Message: "at least one item is required"}
	}
	if id, ok, err := existingReceipt(ctx, s.db, "draft_backlog", in.IdempotencyKey); err != nil {
		return BacklogBatch{}, err
	} else if ok {
		return s.getBatch(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return BacklogBatch{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return BacklogBatch{}, err
	}
	if p.Status != ProjectResearch {
		return BacklogBatch{}, transitionError("project", p.ID, string(p.Status), string(ProjectBacklogReview))
	}
	var reports int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM research_reports WHERE project_id=? AND milestone_id IS NULL AND complete=1`, p.ID).Scan(&reports); err != nil {
		return BacklogBatch{}, err
	}
	if reports == 0 {
		return BacklogBatch{}, fmt.Errorf("%w: completed project research is required", ErrConflict)
	}
	now := s.now()
	batch := BacklogBatch{ID: newID("batch"), ProjectID: p.ID, Status: BacklogDraft, CreatedAt: now, Items: make([]BacklogItem, 0, len(in.Items))}
	if _, err = tx.ExecContext(ctx, `INSERT INTO backlog_batches(id,project_id,status,created_at) VALUES(?,?,?,?)`, batch.ID, p.ID, batch.Status, timestamp(now)); err != nil {
		return BacklogBatch{}, err
	}
	var position int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position),0) FROM backlog_items`).Scan(&position); err != nil {
		return BacklogBatch{}, err
	}
	for _, proposed := range in.Items {
		if err = required("items.title", proposed.Title); err != nil {
			return BacklogBatch{}, err
		}
		position++
		item := BacklogItem{ID: newID("backlog"), BatchID: batch.ID, Title: strings.TrimSpace(proposed.Title), Notes: proposed.Notes, Area: proposed.Area, Status: BacklogDraft, Position: position, CreatedAt: now, UpdatedAt: now}
		if _, err = tx.ExecContext(ctx, `INSERT INTO backlog_items(id,project_id,batch_id,title,notes,area,status,position,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, item.ID, p.ID, batch.ID, item.Title, item.Notes, item.Area, item.Status, item.Position, timestamp(now), timestamp(now)); err != nil {
			return BacklogBatch{}, err
		}
		batch.Items = append(batch.Items, item)
	}
	if err = updateProjectStatus(ctx, tx, p, ProjectBacklogReview, "backlog drafted", nil, now); err == nil {
		err = receipt(ctx, tx, "draft_backlog", in.IdempotencyKey, batch.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return batch, err
}

func (s *Service) ApproveBacklog(ctx context.Context, in BacklogApprovalInput) (BacklogBatch, error) {
	if err := required("batch_id", in.BatchID); err != nil {
		return BacklogBatch{}, err
	}
	if err := validLifecycleActor(in.Actor); err != nil {
		return BacklogBatch{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return BacklogBatch{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return BacklogBatch{}, err
	}
	if p.Status != ProjectBacklogReview {
		return BacklogBatch{}, transitionError("project", p.ID, string(p.Status), string(ProjectReady))
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `UPDATE backlog_batches SET status='ready',approved_run_id=?,approved_session_id=?,approved_agent_id=?,approved_human=?,approved_at=? WHERE id=? AND project_id=? AND status='draft'`, in.Actor.RunID, in.Actor.SessionID, in.Actor.AgentID, in.Actor.Human, timestamp(now), in.BatchID, p.ID)
	if err != nil {
		return BacklogBatch{}, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return BacklogBatch{}, fmt.Errorf("%w: backlog batch is missing or already approved", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE backlog_items SET status='ready',updated_at=? WHERE batch_id=? AND status='draft'`, timestamp(now), in.BatchID); err != nil {
		return BacklogBatch{}, err
	}
	if err = updateProjectStatus(ctx, tx, p, ProjectReady, "backlog approved", &in.Actor, now); err == nil {
		err = receipt(ctx, tx, "approve_backlog", in.IdempotencyKey, in.BatchID, now)
	}
	batch, getErr := batchTx(ctx, tx, in.BatchID)
	if err == nil {
		err = getErr
	}
	if err == nil {
		err = tx.Commit()
	}
	return batch, err
}

func (s *Service) ListBacklog(ctx context.Context) ([]BacklogItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,batch_id,title,notes,area,status,position,created_at,updated_at FROM backlog_items ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []BacklogItem{}
	for rows.Next() {
		item, err := scanBacklog(rows)
		if err != nil {
			return nil, err
		}
		item.MilestoneIDs, err = s.backlogMilestones(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanBacklog(row rowScanner) (BacklogItem, error) {
	var item BacklogItem
	var batch sql.NullString
	var created, updated string
	if err := row.Scan(&item.ID, &batch, &item.Title, &item.Notes, &item.Area, &item.Status, &item.Position, &created, &updated); err != nil {
		return item, err
	}
	item.BatchID = batch.String
	var err error
	item.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		item.UpdatedAt, err = parseTimestamp(updated)
	}
	return item, err
}

func (s *Service) backlogMilestones(ctx context.Context, itemID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT milestone_id FROM milestone_backlog_items WHERE backlog_item_id=? ORDER BY milestone_id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) UpdateBacklog(ctx context.Context, item BacklogItem) (BacklogItem, error) {
	if err := required("id", item.ID); err != nil {
		return BacklogItem{}, err
	}
	if err := required("title", item.Title); err != nil {
		return BacklogItem{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return BacklogItem{}, err
	}
	defer tx.Rollback()
	stored, err := backlogTx(ctx, tx, item.ID)
	if err != nil {
		return BacklogItem{}, err
	}
	if item.Status != "" && item.Status != stored.Status {
		return BacklogItem{}, fmt.Errorf("%w: backlog status is lifecycle-owned", ErrInvalidTransition)
	}
	if stored.Status == BacklogCommitted || stored.Status == BacklogDelivered {
		return BacklogItem{}, fmt.Errorf("%w: committed backlog content is immutable", ErrConflict)
	}
	now := s.now()
	_, err = tx.ExecContext(ctx, `UPDATE backlog_items SET title=?,notes=?,area=?,updated_at=? WHERE id=?`, strings.TrimSpace(item.Title), item.Notes, item.Area, timestamp(now), item.ID)
	if err == nil {
		stored.Title, stored.Notes, stored.Area, stored.UpdatedAt = strings.TrimSpace(item.Title), item.Notes, item.Area, now
		err = tx.Commit()
	}
	return stored, err
}

func backlogTx(ctx context.Context, tx *sql.Tx, id string) (BacklogItem, error) {
	item, err := scanBacklog(tx.QueryRowContext(ctx, `SELECT id,batch_id,title,notes,area,status,position,created_at,updated_at FROM backlog_items WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return item, notFound("backlog item", id)
	}
	return item, err
}

func (s *Service) RemoveBacklog(ctx context.Context, id string) error {
	tx, err := begin(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, err := backlogTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if item.Status != BacklogDraft && item.Status != BacklogRejected {
		return fmt.Errorf("%w: only draft or rejected backlog can be removed", ErrInvalidTransition)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM backlog_items WHERE id=?`, id); err == nil {
		err = resequence(ctx, tx, "backlog_items", s.now())
	}
	if err == nil {
		err = tx.Commit()
	}
	return err
}

func (s *Service) ReorderBacklog(ctx context.Context, id string, position int) error {
	return s.reorder(ctx, "backlog_items", id, position)
}

func (s *Service) reorder(ctx context.Context, table, id string, position int) error {
	if position < 1 {
		return &ValidationError{Field: "position", Message: "must be at least 1"}
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current, count int
	if err = tx.QueryRowContext(ctx, `SELECT position FROM `+table+` WHERE id=?`, id).Scan(&current); err == sql.ErrNoRows {
		return notFound(table, id)
	}
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
		return err
	}
	if position > count {
		return &ValidationError{Field: "position", Message: fmt.Sprintf("must not exceed %d", count)}
	}
	if position < current {
		_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET position=position+1 WHERE position>=? AND position<?`, position, current)
	} else if position > current {
		_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET position=position-1 WHERE position>? AND position<=?`, current, position)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET position=?,updated_at=? WHERE id=?`, position, timestamp(s.now()), id)
	}
	if err == nil {
		err = tx.Commit()
	}
	return err
}

func resequence(ctx context.Context, tx *sql.Tx, table string, now interface{}) error {
	_, err := tx.ExecContext(ctx, `WITH ranked AS (SELECT id,row_number() OVER (ORDER BY position,id) n FROM `+table+`) UPDATE `+table+` SET position=(SELECT n FROM ranked WHERE ranked.id=`+table+`.id)`)
	return err
}

func (s *Service) getBatch(ctx context.Context, id string) (BacklogBatch, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return BacklogBatch{}, err
	}
	defer tx.Rollback()
	b, err := batchTx(ctx, tx, id)
	if err == nil {
		err = tx.Commit()
	}
	return b, err
}
func batchTx(ctx context.Context, tx *sql.Tx, id string) (BacklogBatch, error) {
	var b BacklogBatch
	var run, session, agent, approved sql.NullString
	var human sql.NullBool
	var created string
	err := tx.QueryRowContext(ctx, `SELECT id,project_id,status,approved_run_id,approved_session_id,approved_agent_id,approved_human,created_at,approved_at FROM backlog_batches WHERE id=?`, id).Scan(&b.ID, &b.ProjectID, &b.Status, &run, &session, &agent, &human, &created, &approved)
	if err != nil {
		return b, err
	}
	b.CreatedAt, err = parseTimestamp(created)
	if approved.Valid {
		value, e := parseTimestamp(approved.String)
		b.ApprovedAt = &value
		if err == nil {
			err = e
		}
		actor := Actor{RunID: run.String, SessionID: session.String, AgentID: agent.String, Human: human.Bool}
		b.ApprovedBy = &actor
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,batch_id,title,notes,area,status,position,created_at,updated_at FROM backlog_items WHERE batch_id=? ORDER BY position,id`, id)
	if e != nil {
		return b, e
	}
	defer rows.Close()
	for rows.Next() {
		item, e := scanBacklog(rows)
		if e != nil {
			return b, e
		}
		b.Items = append(b.Items, item)
	}
	if err == nil {
		err = rows.Err()
	}
	return b, err
}
