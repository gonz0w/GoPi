package runtime

import (
	"context"
	"errors"
	"slices"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/codeintel"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/specloop"
	"forge/internal/tool"
)

func spanRef(card codeintel.Card) specloop.SpanRef {
	s := card.Symbol
	return specloop.SpanRef{Path: s.File, Name: s.Name, Line: s.Line, Identity: card.Identity}
}

// Only the claimed executor with existing write authority can select spans.
// An unavailable authority leaves the ordinary read-only locator intact.
func (rt *Runtime) executorLocator(ctx context.Context, ag agent.Agent, repair bool) codeintel.Locator {
	l := codeintel.Locator{Catalog: rt.Intel, Allow: func(path string) bool {
		return rt.Policies != nil && rt.Policies.CheckPath(ag.Policy, path, "read") == nil
	}}
	attempt := specloop.ExecutionAttempt(ctx)
	task, ok := specloop.ExecutionTask(ctx)
	p, err := authz.RequirePrincipal(ctx)
	if !ok || attempt == "" || err != nil || p.Human || p.AgentID != "executor" || ag.Name != p.AgentID || !ag.LifecycleGated || !slices.Contains(ag.Tools, "files.write") {
		return l
	}
	effect, err := rt.Tools.Effect("files.write")
	req := policy.Request{AgentID: p.AgentID, SessionID: p.SessionID, RunID: p.RunID, Policy: ag.Policy, ToolID: "files.write"}
	if err != nil || effect != tool.EffectMutation || rt.Policies == nil || !rt.Policies.Evaluate(req).Allowed {
		return l
	}
	svc, err := rt.planningService(ctx)
	if err != nil {
		return l
	}
	action, err := svc.NextAction(ctx, planning.Actor{RunID: p.RunID, SessionID: p.SessionID, AgentID: p.AgentID})
	if err != nil || action.Kind != planning.ActionSettleAttempt || action.AttemptID != attempt || action.TaskID != task.ID {
		return l
	}
	l.SpanAttempt = attempt
	selected := specloop.SelectedSpans(ctx)
	l.Editable = func(card codeintel.Card, direct bool) bool {
		eligible := direct
		if repair {
			// A diagnostic can refresh a prior target but cannot grant a new one.
			eligible = slices.Contains(selected, spanRef(card))
		}
		return eligible && rt.Policies.CheckPath(ag.Policy, card.Symbol.File, "write") == nil
	}
	return l
}

// ResolveExecutorSpan accepts only an ID retained after context fitting.
// Reparse current bytes and recompute the binding instead of trusting offsets.
func (rt *Runtime) ResolveExecutorSpan(ctx context.Context, id string) (codeintel.SourceSpan, error) {
	unavailable := errors.New("executor span unavailable")
	ref, ok := specloop.ExecutionSpan(ctx, id)
	if !ok || rt.Policies == nil || rt.Agents == nil || rt.Tools == nil {
		return codeintel.SourceSpan{}, unavailable
	}
	ag, err := rt.Agents.Get("executor")
	if err != nil || rt.resolveAgentTools(&ag) != nil {
		return codeintel.SourceSpan{}, unavailable
	}
	locator := rt.executorLocator(ctx, ag, false)
	if locator.Editable == nil {
		return codeintel.SourceSpan{}, unavailable
	}
	symbol := codeintel.Symbol{File: ref.Path, Name: ref.Name, Line: ref.Line}
	cards, err := locator.Materialize(ctx, []codeintel.Symbol{symbol}, rt.repositoryContextBudget())
	if err != nil || len(cards) != 1 || cards[0].SpanID != id || ctx.Err() != nil {
		return codeintel.SourceSpan{}, unavailable
	}
	return cards[0].Target, nil
}
