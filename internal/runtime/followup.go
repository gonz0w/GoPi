package runtime

import (
	"context"
	"os"
	"path/filepath"

	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/project"
	"forge/internal/session"
)

type followupKey struct{}

func waitsForDecision(action planning.NextAction) bool {
	switch action.Kind {
	case planning.ActionApproveBrief, planning.ActionApproveBacklog, planning.ActionApproveRoadmap, planning.ActionRecordUAT, planning.ActionResolveBlocker, planning.ActionAddOrAnswerQuestion:
		return true
	case planning.ActionCreateMilestone:
		return action.ProposalID != ""
	}
	return false
}

// CheckFollowup never grants tool access. Dispatch still checks every tool.
func (rt *Runtime) CheckFollowup(ctx context.Context, s *session.Session, viewer, text string, version uint64) (context.Context, string) {
	ag, _, err := rt.resolveAgentModel(viewer)
	if err != nil {
		return ctx, "Agent unavailable or permission changed"
	}
	if rt.Models.Revision() != version {
		return ctx, "Model changed"
	}
	cfg := rt.Cfg.Runtime.Context
	if model.EstimateTokens([]model.Message{{Role: "system", Content: ag.SystemPrompt + repositoryContextText(s)}, {Role: "user", Content: text}})+128 > cfg.MaxTokens-cfg.ReserveTokens {
		return ctx, "Context budget exceeded"
	}
	ws := rt.Cfg.Runtime.Workspace
	if ws != "" {
		if _, err := os.Stat(filepath.Join(project.Dir(ws), "workflow.db")); err == nil {
			svc, err := rt.PlanningService(ctx)
			if err != nil {
				return ctx, "Cannot check project state"
			}
			action, err := svc.NextAction(ctx, planning.Actor{AgentID: "local-user", SessionID: s.ID, Human: true})
			if err != nil {
				return ctx, "Cannot check project state"
			}
			if waitsForDecision(action) {
				return ctx, "Project decision pending"
			}
		} else if !os.IsNotExist(err) || ag.LifecycleGated {
			return ctx, "Cannot check project state"
		}
	}
	return context.WithValue(ctx, followupKey{}, version), ""
}
