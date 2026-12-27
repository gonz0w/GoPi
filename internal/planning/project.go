package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *Service) StartProject(ctx context.Context, in StartProjectInput) (Project, error) {
	if err := required("name", in.Name); err != nil {
		return Project{}, err
	}
	if id, ok, err := existingReceipt(ctx, s.db, "start_project", in.IdempotencyKey); err != nil {
		return Project{}, err
	} else if ok {
		return s.getProjectByID(ctx, id)
	}
	now := s.now()
	project := Project{ID: newID("project"), Name: strings.TrimSpace(in.Name), Profile: in.Profile, Status: ProjectInterviewing, CreatedAt: now, UpdatedAt: now}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO projects(id,name,profile,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, project.ID, project.Name, project.Profile, project.Status, timestamp(now), timestamp(now)); err != nil {
		if isConstraint(err) {
			return Project{}, fmt.Errorf("%w: project already exists", ErrConflict)
		}
		return Project{}, err
	}
	if err = journal(ctx, tx, "project", project.ID, "", string(project.Status), "project started", nil, now); err == nil {
		err = receipt(ctx, tx, "start_project", in.IdempotencyKey, project.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return project, err
}

func (s *Service) GetProject(ctx context.Context) (Project, error) { return projectDB(ctx, s.db) }

func (s *Service) getProjectByID(ctx context.Context, projectID string) (Project, error) {
	p, err := projectDB(ctx, s.db)
	if err == nil && p.ID != projectID {
		return Project{}, notFound("project", projectID)
	}
	return p, err
}

func (s *Service) AddQuestion(ctx context.Context, in QuestionInput) (Question, error) {
	if err := required("prompt", in.Prompt); err != nil {
		return Question{}, err
	}
	if id, ok, err := existingReceipt(ctx, s.db, "add_question", in.IdempotencyKey); err != nil {
		return Question{}, err
	} else if ok {
		return s.getQuestion(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Question{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Question{}, err
	}
	if p.Status != ProjectInterviewing {
		return Question{}, transitionError("project", p.ID, string(p.Status), string(ProjectInterviewing))
	}
	var position int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position),0)+1 FROM questions WHERE project_id=?`, p.ID).Scan(&position); err != nil {
		return Question{}, err
	}
	now := s.now()
	q := Question{ID: newID("question"), ProjectID: p.ID, Prompt: strings.TrimSpace(in.Prompt), Position: position, CreatedAt: now}
	_, err = tx.ExecContext(ctx, `INSERT INTO questions(id,project_id,prompt,position,created_at) VALUES(?,?,?,?,?)`, q.ID, q.ProjectID, q.Prompt, q.Position, timestamp(now))
	if err == nil {
		err = receipt(ctx, tx, "add_question", in.IdempotencyKey, q.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return q, err
}

func (s *Service) AnswerQuestion(ctx context.Context, in AnswerInput) (Question, error) {
	if err := required("question_id", in.QuestionID); err != nil {
		return Question{}, err
	}
	if err := required("answer", in.Answer); err != nil {
		return Question{}, err
	}
	if id, ok, err := existingReceipt(ctx, s.db, "answer_question", in.IdempotencyKey); err != nil {
		return Question{}, err
	} else if ok {
		return s.getQuestion(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Question{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Question{}, err
	}
	if p.Status != ProjectInterviewing {
		return Question{}, transitionError("project", p.ID, string(p.Status), string(ProjectInterviewing))
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `UPDATE questions SET answer=?,answered_at=? WHERE id=? AND project_id=? AND answer IS NULL`, strings.TrimSpace(in.Answer), timestamp(now), in.QuestionID, p.ID)
	if err != nil {
		return Question{}, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return Question{}, fmt.Errorf("%w: question is missing or already answered", ErrConflict)
	}
	if err = receipt(ctx, tx, "answer_question", in.IdempotencyKey, in.QuestionID, now); err != nil {
		return Question{}, err
	}
	q, err := questionTx(ctx, tx, in.QuestionID)
	if err == nil {
		err = tx.Commit()
	}
	return q, err
}

func (s *Service) getQuestion(ctx context.Context, questionID string) (Question, error) {
	return scanQuestion(s.db.QueryRowContext(ctx, `SELECT id,project_id,prompt,position,answer,answered_at,created_at FROM questions WHERE id=?`, questionID))
}

func (s *Service) ListQuestions(ctx context.Context) ([]Question, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,project_id,prompt,position,answer,answered_at,created_at FROM questions ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	questions := []Question{}
	for rows.Next() {
		question, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		questions = append(questions, question)
	}
	return questions, rows.Err()
}

func questionTx(ctx context.Context, tx *sql.Tx, questionID string) (Question, error) {
	return scanQuestion(tx.QueryRowContext(ctx, `SELECT id,project_id,prompt,position,answer,answered_at,created_at FROM questions WHERE id=?`, questionID))
}

func scanQuestion(row rowScanner) (Question, error) {
	var q Question
	var answer, answered sql.NullString
	var created string
	if err := row.Scan(&q.ID, &q.ProjectID, &q.Prompt, &q.Position, &answer, &answered, &created); err != nil {
		if err == sql.ErrNoRows {
			return q, notFound("question", "")
		}
		return q, err
	}
	q.Answer = answer.String
	var err error
	q.CreatedAt, err = parseTimestamp(created)
	if err == nil && answered.Valid {
		value, e := parseTimestamp(answered.String)
		q.Answered, err = &value, e
	}
	return q, err
}

func (s *Service) SaveBrief(ctx context.Context, in BriefInput) (Brief, error) {
	if err := required("body", in.Body); err != nil {
		return Brief{}, err
	}
	if id, ok, err := existingReceipt(ctx, s.db, "save_brief", in.IdempotencyKey); err != nil {
		return Brief{}, err
	} else if ok {
		return s.getBrief(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Brief{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Brief{}, err
	}
	if p.Status != ProjectInterviewing && p.Status != ProjectBriefReview {
		return Brief{}, transitionError("project", p.ID, string(p.Status), string(ProjectBriefReview))
	}
	var unanswered int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM questions WHERE project_id=? AND answer IS NULL`, p.ID).Scan(&unanswered); err != nil {
		return Brief{}, err
	}
	if unanswered != 0 {
		return Brief{}, fmt.Errorf("%w: %d adaptive questions remain unanswered", ErrConflict, unanswered)
	}
	var version int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM briefs WHERE project_id=?`, p.ID).Scan(&version); err != nil {
		return Brief{}, err
	}
	now := s.now()
	brief := Brief{ID: newID("brief"), ProjectID: p.ID, Body: strings.TrimSpace(in.Body), Version: version, CreatedAt: now}
	_, err = tx.ExecContext(ctx, `INSERT INTO briefs(id,project_id,body,version,created_at) VALUES(?,?,?,?,?)`, brief.ID, p.ID, brief.Body, version, timestamp(now))
	if err == nil && p.Status == ProjectInterviewing {
		err = updateProjectStatus(ctx, tx, p, ProjectBriefReview, "brief saved", nil, now)
	}
	if err == nil {
		err = receipt(ctx, tx, "save_brief", in.IdempotencyKey, brief.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return brief, err
}

func (s *Service) getBrief(ctx context.Context, briefID string) (Brief, error) {
	return scanBrief(s.db.QueryRowContext(ctx, `SELECT id,project_id,body,version,approved_at,created_at FROM briefs WHERE id=?`, briefID))
}

func (s *Service) CurrentBrief(ctx context.Context) (*Brief, error) {
	brief, err := scanBrief(s.db.QueryRowContext(ctx, `SELECT id,project_id,body,version,approved_at,created_at FROM briefs ORDER BY version DESC,id DESC LIMIT 1`))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &brief, nil
}

func scanBrief(row rowScanner) (Brief, error) {
	var b Brief
	var approved sql.NullString
	var created string
	if err := row.Scan(&b.ID, &b.ProjectID, &b.Body, &b.Version, &approved, &created); err != nil {
		return b, err
	}
	var err error
	b.CreatedAt, err = parseTimestamp(created)
	if err == nil && approved.Valid {
		value, e := parseTimestamp(approved.String)
		b.Approved, err = &value, e
	}
	return b, err
}

func (s *Service) ApproveBrief(ctx context.Context, actor Actor) (Project, error) {
	if err := validLifecycleActor(actor); err != nil {
		return Project{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Project{}, err
	}
	if p.Status != ProjectBriefReview {
		return Project{}, transitionError("project", p.ID, string(p.Status), string(ProjectResearch))
	}
	var briefID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM briefs WHERE project_id=? ORDER BY version DESC LIMIT 1`, p.ID).Scan(&briefID)
	if err == sql.ErrNoRows {
		return Project{}, fmt.Errorf("%w: no brief to approve", ErrConflict)
	}
	if err != nil {
		return Project{}, err
	}
	now := s.now()
	if _, err = tx.ExecContext(ctx, `UPDATE briefs SET approved_at=? WHERE id=? AND approved_at IS NULL`, timestamp(now), briefID); err != nil {
		return Project{}, err
	}
	if err = updateProjectStatus(ctx, tx, p, ProjectResearch, "brief approved", &actor, now); err == nil {
		err = tx.Commit()
	}
	p.Status, p.UpdatedAt = ProjectResearch, now
	return p, err
}

func (s *Service) RecordResearch(ctx context.Context, in ResearchInput) (ResearchReport, error) {
	if in.MilestoneID != "" {
		return ResearchReport{}, &ValidationError{Field: "milestone_id", Message: "use RecordMilestoneResearch"}
	}
	return s.recordResearch(ctx, in, false)
}

func (s *Service) CompleteProject(ctx context.Context, actor Actor) (Project, error) {
	if err := validLifecycleActor(actor); err != nil {
		return Project{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Project{}, err
	}
	if p.Status == ProjectComplete {
		return p, nil
	}
	if p.Status != ProjectReady {
		return Project{}, transitionError("project", p.ID, string(p.Status), string(ProjectComplete))
	}
	var active, remaining int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM active_milestone WHERE milestone_id IS NOT NULL`).Scan(&active); err != nil {
		return Project{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM backlog_items WHERE project_id=? AND status IN ('draft','ready','committed')`, p.ID).Scan(&remaining); err != nil {
		return Project{}, err
	}
	if active != 0 || remaining != 0 {
		return Project{}, fmt.Errorf("%w: active milestone or unfinished backlog remains", ErrConflict)
	}
	now := s.now()
	if err = updateProjectStatus(ctx, tx, p, ProjectComplete, "project closed", &actor, now); err == nil {
		err = tx.Commit()
	}
	p.Status, p.UpdatedAt = ProjectComplete, now
	return p, err
}

func (s *Service) recordResearch(ctx context.Context, in ResearchInput, milestone bool) (ResearchReport, error) {
	if err := required("scope", in.Scope); err != nil {
		return ResearchReport{}, err
	}
	if err := required("summary", in.Summary); err != nil {
		return ResearchReport{}, err
	}
	op := "record_project_research"
	if milestone {
		op = "record_milestone_research"
	}
	if id, ok, err := existingReceipt(ctx, s.db, op, in.IdempotencyKey); err != nil {
		return ResearchReport{}, err
	} else if ok {
		return s.getResearch(ctx, id)
	}
	sources, err := encodeJSON(in.Sources)
	if err != nil {
		return ResearchReport{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return ResearchReport{}, err
	}
	defer tx.Rollback()
	p, err := projectTx(ctx, tx)
	if err != nil {
		return ResearchReport{}, err
	}
	if !milestone && p.Status != ProjectResearch {
		return ResearchReport{}, transitionError("project", p.ID, string(p.Status), string(ProjectResearch))
	}
	if milestone {
		if err = validateMilestoneResearchState(ctx, tx, in.MilestoneID, in.Complete, s.now()); err != nil {
			return ResearchReport{}, err
		}
	}
	now := s.now()
	report := ResearchReport{ID: newID("research"), ProjectID: p.ID, MilestoneID: in.MilestoneID, Scope: strings.TrimSpace(in.Scope), Summary: strings.TrimSpace(in.Summary), Sources: in.Sources, Complete: in.Complete, CreatedAt: now}
	var milestoneID any
	if in.MilestoneID != "" {
		milestoneID = in.MilestoneID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO research_reports(id,project_id,milestone_id,scope,summary,sources_json,complete,created_at) VALUES(?,?,?,?,?,?,?,?)`, report.ID, p.ID, milestoneID, report.Scope, report.Summary, sources, in.Complete, timestamp(now))
	if err == nil {
		err = receipt(ctx, tx, op, in.IdempotencyKey, report.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return report, err
}

func (s *Service) getResearch(ctx context.Context, reportID string) (ResearchReport, error) {
	return scanResearch(s.db.QueryRowContext(ctx, `SELECT id,project_id,milestone_id,scope,summary,sources_json,complete,created_at FROM research_reports WHERE id=?`, reportID))
}

func (s *Service) ListResearch(ctx context.Context, milestoneID string) ([]ResearchReport, error) {
	query := `SELECT id,project_id,milestone_id,scope,summary,sources_json,complete,created_at FROM research_reports WHERE milestone_id IS NULL ORDER BY created_at,id`
	args := []any{}
	if milestoneID != "" {
		query = `SELECT id,project_id,milestone_id,scope,summary,sources_json,complete,created_at FROM research_reports WHERE milestone_id=? ORDER BY created_at,id`
		args = append(args, milestoneID)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := []ResearchReport{}
	for rows.Next() {
		report, err := scanResearch(rows)
		if err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

func scanResearch(row rowScanner) (ResearchReport, error) {
	var r ResearchReport
	var milestone sql.NullString
	var sources, created string
	err := row.Scan(&r.ID, &r.ProjectID, &milestone, &r.Scope, &r.Summary, &sources, &r.Complete, &created)
	if err != nil {
		return r, err
	}
	r.MilestoneID = milestone.String
	err = json.Unmarshal([]byte(sources), &r.Sources)
	if err == nil {
		r.CreatedAt, err = parseTimestamp(created)
	}
	return r, err
}
