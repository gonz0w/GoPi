package planning

import (
	"context"
	"database/sql"
)

func (s *Service) NextAction(ctx context.Context, actor Actor) (NextAction, error) {
	p, err := s.GetProject(ctx)
	if IsNotFound(err) {
		return NextAction{Kind: ActionStartProject}, nil
	}
	if err != nil {
		return NextAction{}, err
	}
	action := NextAction{ProjectID: p.ID}
	switch p.Status {
	case ProjectInterviewing:
		var id string
		err = s.db.QueryRowContext(ctx, `SELECT id FROM questions WHERE project_id=? AND answer IS NULL ORDER BY position,id LIMIT 1`, p.ID).Scan(&id)
		if err == nil {
			action.Kind, action.QuestionID = ActionAddOrAnswerQuestion, id
			return action, nil
		}
		if err != sql.ErrNoRows {
			return NextAction{}, err
		}
		var count int
		if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM briefs WHERE project_id=?`, p.ID).Scan(&count); err != nil {
			return NextAction{}, err
		}
		action.Kind = ActionSaveBrief
		return action, nil
	case ProjectBriefReview:
		action.Kind = ActionApproveBrief
		return action, nil
	case ProjectResearch:
		var complete int
		if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM research_reports WHERE project_id=? AND milestone_id IS NULL AND complete=1`, p.ID).Scan(&complete); err != nil {
			return NextAction{}, err
		}
		if complete == 0 {
			action.Kind = ActionRecordProjectResearch
		} else {
			action.Kind = ActionDraftBacklog
		}
		return action, nil
	case ProjectBacklogReview:
		action.Kind = ActionApproveBacklog
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM backlog_batches WHERE project_id=? AND status='draft' ORDER BY created_at DESC,id DESC LIMIT 1`, p.ID).Scan(&action.BatchID)
		return action, nil
	case ProjectComplete:
		action.Kind = ActionProjectComplete
		return action, nil
	}
	m, err := s.ActiveMilestone(ctx)
	if err != nil {
		return NextAction{}, err
	}
	if m == nil {
		err = s.db.QueryRowContext(ctx, `SELECT id FROM milestone_proposals WHERE project_id=? AND confirmed_at IS NULL AND superseded_at IS NULL ORDER BY created_at DESC,id DESC LIMIT 1`, p.ID).Scan(&action.ProposalID)
		if err == nil {
			action.Kind = ActionCreateMilestone
			return action, nil
		}
		if err != sql.ErrNoRows {
			return NextAction{}, err
		}
		var ready int
		if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM backlog_items WHERE project_id=? AND status='ready'`, p.ID).Scan(&ready); err != nil {
			return NextAction{}, err
		}
		if ready > 0 {
			action.Kind = ActionCreateMilestone
		} else {
			action.Kind = ActionProjectComplete
		}
		return action, nil
	}
	action.MilestoneID = m.ID
	switch m.Status {
	case MilestoneResearchPending, MilestoneResearching:
		action.Kind = ActionRecordMilestoneResearch
	case MilestoneRoadmapReview:
		var roadmapID string
		var approved sql.NullString
		err = s.db.QueryRowContext(ctx, `SELECT id,approved_at FROM roadmap_versions WHERE milestone_id=? ORDER BY version DESC LIMIT 1`, m.ID).Scan(&roadmapID, &approved)
		if err == sql.ErrNoRows {
			action.Kind = ActionSaveRoadmap
		} else if err != nil {
			return NextAction{}, err
		} else {
			action.Kind = ActionApproveRoadmap
		}
	case MilestoneReady, MilestoneExecuting:
		if actor.RunID != "" && actor.SessionID != "" && actor.AgentID != "" && !actor.Human {
			err = s.db.QueryRowContext(ctx, `SELECT attempt_id,task_id FROM claims WHERE run_id=? AND session_id=? AND agent_id=? AND settled_at IS NULL ORDER BY claimed_at,id LIMIT 1`, actor.RunID, actor.SessionID, actor.AgentID).Scan(&action.AttemptID, &action.TaskID)
			if err == nil {
				action.Kind = ActionSettleAttempt
				return action, nil
			}
			if err != sql.ErrNoRows {
				return NextAction{}, err
			}
		}
		err = s.db.QueryRowContext(ctx, `SELECT t.id,p.id FROM tasks t JOIN phases p ON p.id=t.phase_id WHERE p.milestone_id=? AND t.status='implemented' ORDER BY p.position,t.position,t.id LIMIT 1`, m.ID).Scan(&action.TaskID, &action.PhaseID)
		if err == nil {
			action.Kind = ActionVerifyTask
			return action, nil
		}
		if err != sql.ErrNoRows {
			return NextAction{}, err
		}
		err = s.db.QueryRowContext(ctx, `SELECT t.id,p.id FROM tasks t JOIN phases p ON p.id=t.phase_id WHERE p.milestone_id=? AND t.status IN ('pending','rework') AND p.status IN ('ready','executing','verifying') AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks dep ON dep.id=d.depends_on_task_id WHERE d.task_id=t.id AND dep.status<>'verified') ORDER BY p.position,t.position,t.id LIMIT 1`, m.ID).Scan(&action.TaskID, &action.PhaseID)
		if err == nil {
			action.Kind = ActionClaimTask
			return action, nil
		}
		if err != sql.ErrNoRows {
			return NextAction{}, err
		}
		err = s.db.QueryRowContext(ctx, `SELECT id FROM phases WHERE milestone_id=? AND status='sketch' ORDER BY position LIMIT 1`, m.ID).Scan(&action.PhaseID)
		if err == nil {
			action.Kind = ActionPlanNextPhase
		} else if err == sql.ErrNoRows {
			action.Kind = ActionValidateMilestone
		} else {
			return NextAction{}, err
		}
	case MilestoneVerifying:
		action.Kind = ActionValidateMilestone
	case MilestoneUATPending:
		action.Kind = ActionValidateMilestone
	case MilestoneBlocked:
		action.Kind = ActionResolveBlocker
	default:
		action.Kind = ActionProjectComplete
	}
	return action, nil
}
