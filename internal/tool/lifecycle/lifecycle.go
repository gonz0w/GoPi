package lifecycle

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"forge/internal/authz"
	"forge/internal/ferr"
	"forge/internal/planning"
	"forge/internal/specloop"
	"forge/internal/tool"
)

type Provider func(context.Context) (planning.API, error)

func Register(registry *tool.Registry, provider Provider, catalog *specloop.Catalog) {
	registry.RegisterEffect(statusTool{provider: provider}, tool.EffectReadOnly)
	registry.RegisterEffect(projectTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(researchTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(backlogTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(milestoneTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(roadmapTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(phaseTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(taskTool{provider: provider}, tool.EffectLifecycle)
	registry.RegisterEffect(checksTool{provider: provider, catalog: catalog}, tool.EffectLifecycle)
	registry.RegisterEffect(verifyTool{provider: provider, catalog: catalog}, tool.EffectLifecycle)
	registry.RegisterEffect(uatTool{provider: provider}, tool.EffectLifecycle)
}

func RegisterLoop(registry *tool.Registry, provider Provider, loop specloop.Coordinator) {
	registry.RegisterEffect(loopTool{provider: provider, loop: loop}, tool.EffectLifecycle)
}

type loopTool struct {
	provider Provider
	loop     specloop.Coordinator
}

func (loopTool) Name() string { return "lifecycle.loop" }
func (loopTool) Description() string {
	return "run named checks and repair the owned claim until pass or honest stop."
}
func (loopTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Run the spec-build loop", map[string]any{
		"attempt_id":      map[string]any{"type": "string"},
		"idempotency_key": map[string]any{"type": "string"},
	}, []string{"attempt_id"})
}
func (t loopTool) Execute(ctx context.Context, raw json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		AttemptID      string `json:"attempt_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	if strings.TrimSpace(in.AttemptID) == "" {
		return failed(ferr.Tool("args", "attempt_id is required"))
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	action, err := authorizedAction(ctx, service, actor, planning.ActionSettleAttempt)
	if err != nil {
		return failed(err)
	}
	if action.AttemptID != in.AttemptID {
		return failed(ferr.Lifecycle("scope", "only the caller-owned attempt may be looped"))
	}
	claimed, err := service.BeginLoop(ctx, actor, in.AttemptID)
	if err != nil {
		return failed(err)
	}
	if claimed == nil || claimed.Attempt.ID != in.AttemptID {
		return failed(ferr.Lifecycle("scope", "only the caller-owned attempt may be looped"))
	}
	coord := t.loop
	coord.Planning = service
	coord.IdempotencyKey = in.IdempotencyKey
	result, err := coord.Run(ctx, *claimed, rt)
	if err != nil {
		return failed(err)
	}
	return encoded(result)
}

type statusTool struct{ provider Provider }

const (
	maxBacklogContextItems = 40
	maxPhaseContextItems   = 24
	maxTaskAchievements    = 32
	maxHandoffEvidence     = 6
)

func (statusTool) Name() string { return "lifecycle.status" }
func (statusTool) Description() string {
	return "Read lifecycle status and the next authorized action."
}
func (statusTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Read Prime Directive status", map[string]any{
		"projection": map[string]any{
			"type": "string", "enum": []string{"full", "directive", "work"}, "default": "full",
		},
	}, nil)
}
func (t statusTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Projection string `json:"projection"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	projection := in.Projection
	if projection == "" {
		projection = "full"
	}
	switch projection {
	case "full", "directive", "work":
	default:
		return failed(ferr.Tool("arguments", "unknown status projection "+projection))
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	action, err := service.NextAction(ctx, actor)
	if err != nil {
		return failed(err)
	}
	out := map[string]any{"next_action": action}
	if projection == "directive" {
		return encoded(out)
	}
	if projection == "work" {
		work, err := projectedWork(ctx, service, action)
		if err != nil {
			return failed(err)
		}
		for key, value := range work {
			out[key] = value
		}
		return encoded(out)
	}
	if projection == "full" {
		status, err := service.Status(ctx)
		if err != nil {
			return failed(err)
		}
		status.NextAction = action
		questions, err := service.ListQuestions(ctx)
		if err != nil {
			return failed(err)
		}
		out["status"] = status
		out["questions"] = questions
	}
	if projection == "full" {
		brief, err := service.CurrentBrief(ctx)
		if err != nil {
			return failed(err)
		}
		projectResearch, err := service.ListResearch(ctx, "")
		if err != nil {
			return failed(err)
		}
		out["brief"] = brief
		out["project_research"] = projectResearch
	}
	if projection == "full" {
		backlog, err := service.ListBacklog(ctx)
		if err != nil {
			return failed(err)
		}
		out["backlog"] = backlog
	}
	if projection == "full" {
		plans, err := fullPlans(ctx, service)
		if err != nil {
			return failed(err)
		}
		out["plans"] = plans
	}
	return encoded(out)
}

func fullPlans(ctx context.Context, service planning.API) ([]map[string]any, error) {
	milestones, err := service.ListMilestones(ctx)
	if err != nil {
		return nil, err
	}
	plans := make([]map[string]any, 0, len(milestones))
	for _, milestone := range milestones {
		phases, err := service.ListPhases(ctx, milestone.ID)
		if err != nil {
			return nil, err
		}
		phasePlans := make([]map[string]any, 0, len(phases))
		for _, phase := range phases {
			tasks, err := service.ListTasks(ctx, phase.ID)
			if err != nil {
				return nil, err
			}
			phasePlans = append(phasePlans, map[string]any{"phase": phase, "tasks": tasks})
		}
		uat, err := service.ListUAT(ctx, milestone.ID)
		if err != nil {
			return nil, err
		}
		research, err := service.ListResearch(ctx, milestone.ID)
		if err != nil {
			return nil, err
		}
		plans = append(plans, map[string]any{"milestone": milestone, "research": research, "phases": phasePlans, "uat": uat})
	}
	return plans, nil
}

func projectedWork(ctx context.Context, service planning.API, action planning.NextAction) (map[string]any, error) {
	out := map[string]any{}
	switch action.Kind {
	case planning.ActionStartProject, planning.ActionAddOrAnswerQuestion, planning.ActionSaveBrief:
		status, err := service.Status(ctx)
		if err != nil {
			return nil, err
		}
		questions, err := service.ListQuestions(ctx)
		if err != nil {
			return nil, err
		}
		brief, err := service.CurrentBrief(ctx)
		if err != nil {
			return nil, err
		}
		out["status"], out["questions"], out["brief"] = status, compactQuestions(questions), compactBrief(brief)
	case planning.ActionRecordProjectResearch:
		brief, err := service.CurrentBrief(ctx)
		if err != nil {
			return nil, err
		}
		research, err := service.ListResearch(ctx, "")
		if err != nil {
			return nil, err
		}
		out["brief"], out["project_research"] = compactBrief(brief), compactResearch(latestResearch(research))
	case planning.ActionDraftBacklog:
		brief, research, backlog, err := projectMaterial(ctx, service)
		if err != nil {
			return nil, err
		}
		out["brief"], out["project_research"], out["backlog"] = compactBrief(brief), compactResearch(research), compactBacklog(backlog, false)
	case planning.ActionCreateMilestone:
		if action.ProposalID != "" {
			break
		}
		brief, research, backlog, err := projectMaterial(ctx, service)
		if err != nil {
			return nil, err
		}
		plans, err := completedMilestones(ctx, service)
		if err != nil {
			return nil, err
		}
		out["brief"], out["project_research"] = compactBrief(brief), compactResearch(research)
		out["backlog"], out["plans"] = compactBacklog(backlog, true), plans
	case planning.ActionRecordMilestoneResearch:
		brief, research, backlog, err := projectMaterial(ctx, service)
		if err != nil {
			return nil, err
		}
		plans, milestone, err := scopedPlans(ctx, service, action)
		if err != nil {
			return nil, err
		}
		out["brief"], out["project_research"] = compactBrief(brief), compactResearch(research)
		out["backlog"], out["plans"] = compactBacklog(selectBacklog(backlog, milestone.BacklogItemIDs), true), plans
	case planning.ActionSaveRoadmap, planning.ActionPlanNextPhase, planning.ActionVerifyTask, planning.ActionValidateMilestone:
		plans, _, err := scopedPlans(ctx, service, action)
		if err != nil {
			return nil, err
		}
		out["plans"] = plans
	}
	return out, nil
}

func projectMaterial(ctx context.Context, service planning.API) (*planning.Brief, []planning.ResearchReport, []planning.BacklogItem, error) {
	brief, err := service.CurrentBrief(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	research, err := service.ListResearch(ctx, "")
	if err != nil {
		return nil, nil, nil, err
	}
	backlog, err := service.ListBacklog(ctx)
	return brief, latestResearch(research), backlog, err
}

func latestResearch(reports []planning.ResearchReport) []planning.ResearchReport {
	if len(reports) == 0 {
		return []planning.ResearchReport{}
	}
	latest := reports[len(reports)-1]
	for i := len(reports) - 1; i >= 0; i-- {
		if reports[i].Complete {
			latest = reports[i]
			break
		}
	}
	return []planning.ResearchReport{latest}
}

func completedMilestones(ctx context.Context, service planning.API) ([]map[string]any, error) {
	milestones, err := service.ListMilestones(ctx)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, milestone := range milestones {
		if milestone.Status == planning.MilestoneDone {
			out = append(out, map[string]any{"milestone": compactMilestone(milestone)})
		}
	}
	return out, nil
}

func scopedPlans(ctx context.Context, service planning.API, action planning.NextAction) ([]map[string]any, planning.Milestone, error) {
	milestones, err := service.ListMilestones(ctx)
	if err != nil {
		return nil, planning.Milestone{}, err
	}
	var milestone planning.Milestone
	for _, candidate := range milestones {
		if candidate.ID == action.MilestoneID {
			milestone = candidate
			break
		}
	}
	if milestone.ID == "" {
		return []map[string]any{}, milestone, nil
	}
	plan := map[string]any{"milestone": compactMilestone(milestone)}
	switch action.Kind {
	case planning.ActionRecordMilestoneResearch, planning.ActionSaveRoadmap:
		research, err := service.ListResearch(ctx, milestone.ID)
		if err != nil {
			return nil, milestone, err
		}
		plan["research"] = compactResearch(latestResearch(research))
	case planning.ActionPlanNextPhase:
		phases, err := service.ListPhases(ctx, milestone.ID)
		if err != nil {
			return nil, milestone, err
		}
		lastCompleted := ""
		for _, phase := range phases {
			if phase.Status == planning.PhaseComplete {
				lastCompleted = phase.ID
			}
		}
		phases = boundedPhases(phases, action.PhaseID)
		phasePlans := make([]map[string]any, 0, len(phases))
		for _, phase := range phases {
			entry := map[string]any{"phase": compactPhase(phase)}
			if phase.ID == lastCompleted {
				tasks, err := service.ListTasks(ctx, phase.ID)
				if err != nil {
					return nil, milestone, err
				}
				entry["handoff"] = phaseHandoff(tasks)
			}
			phasePlans = append(phasePlans, entry)
		}
		plan["phases"] = phasePlans
	case planning.ActionValidateMilestone:
		phases, err := service.ListPhases(ctx, milestone.ID)
		if err != nil {
			return nil, milestone, err
		}
		phasePlans := make([]map[string]any, 0, min(len(phases), maxPhaseContextItems))
		allTasks := []planning.Task{}
		for _, phase := range phases {
			if len(phasePlans) < maxPhaseContextItems {
				phasePlans = append(phasePlans, map[string]any{"phase": compactPhase(phase)})
			}
			tasks, err := service.ListTasks(ctx, phase.ID)
			if err != nil {
				return nil, milestone, err
			}
			allTasks = append(allTasks, tasks...)
		}
		plan["phase_count"], plan["phases"], plan["handoff"] = len(phases), phasePlans, phaseHandoff(allTasks)
	case planning.ActionVerifyTask:
		tasks, err := service.ListTasks(ctx, action.PhaseID)
		if err != nil {
			return nil, milestone, err
		}
		for _, task := range tasks {
			if task.ID == action.TaskID {
				plan["task"] = compactTask(task, true)
				break
			}
		}
	}
	return []map[string]any{plan}, milestone, nil
}

func compactMilestone(m planning.Milestone) map[string]any {
	return map[string]any{"id": m.ID, "title": clipContext(m.Title, 300), "description": clipContext(m.Description, 2000), "done_when": clipContext(m.DoneWhen, 1200), "status": m.Status}
}

func compactPhase(p planning.Phase) map[string]any {
	return map[string]any{"id": p.ID, "title": clipContext(p.Title, 300), "description": clipContext(p.Description, 1600), "status": p.Status, "position": p.Position}
}

func boundedPhases(phases []planning.Phase, targetID string) []planning.Phase {
	if len(phases) <= maxPhaseContextItems {
		return phases
	}
	target := 0
	for i, phase := range phases {
		if phase.ID == targetID {
			target = i
			break
		}
	}
	start := target - maxPhaseContextItems + 1
	if start < 0 {
		start = 0
	}
	end := min(start+maxPhaseContextItems, len(phases))
	return phases[start:end]
}

func compactBacklog(items []planning.BacklogItem, detailed bool) []map[string]any {
	if len(items) > maxBacklogContextItems {
		items = items[:maxBacklogContextItems]
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry := map[string]any{"id": item.ID, "title": clipContext(item.Title, 300), "area": clipContext(item.Area, 120), "status": item.Status, "position": item.Position}
		if detailed {
			entry["notes"] = clipContext(item.Notes, 600)
		}
		out = append(out, entry)
	}
	return out
}

func selectBacklog(items []planning.BacklogItem, ids []string) []planning.BacklogItem {
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	out := make([]planning.BacklogItem, 0, len(ids))
	for _, item := range items {
		if wanted[item.ID] {
			out = append(out, item)
		}
	}
	return out
}

func phaseHandoff(tasks []planning.Task) map[string]any {
	achievements := make([]map[string]any, 0, min(len(tasks), maxTaskAchievements))
	evidence := make([]map[string]any, 0, maxHandoffEvidence)
	verified := 0
	for _, task := range tasks {
		if task.Status == planning.TaskVerified {
			verified++
		}
		if len(achievements) < maxTaskAchievements {
			achievements = append(achievements, map[string]any{"id": task.ID, "title": clipContext(task.Title, 240), "status": task.Status})
		}
		if len(task.Evidence) > 0 && len(evidence) < maxHandoffEvidence {
			item := task.Evidence[0]
			evidence = append(evidence, map[string]any{"kind": item.Kind, "content": clipContext(item.Content, 300), "uri": clipContext(item.URI, 300)})
		}
	}
	return map[string]any{"task_count": len(tasks), "verified_count": verified, "achievements": achievements, "evidence": evidence}
}

func compactTask(task planning.Task, detailed bool) map[string]any {
	out := map[string]any{"id": task.ID, "title": clipContext(task.Title, 300), "status": task.Status}
	if detailed {
		out["description"] = clipContext(task.Description, 2000)
		out["depends_on"] = task.DependsOn
		criteria := make([]map[string]any, 0, min(len(task.AcceptanceCriteria), 24))
		for _, criterion := range task.AcceptanceCriteria {
			if len(criteria) == 24 {
				break
			}
			criteria = append(criteria, map[string]any{"id": criterion.ID, "description": clipContext(criterion.Description, 500)})
		}
		out["acceptance_criteria"] = criteria
	}
	evidence := make([]map[string]any, 0, min(len(task.Evidence), 8))
	for i, item := range task.Evidence {
		if i == 8 {
			break
		}
		evidence = append(evidence, map[string]any{"kind": item.Kind, "content": clipContext(item.Content, 600), "uri": clipContext(item.URI, 500)})
	}
	if len(evidence) > 0 {
		out["evidence"] = evidence
	}
	return out
}

func compactBrief(brief *planning.Brief) any {
	if brief == nil {
		return nil
	}
	return map[string]any{"version": brief.Version, "body": clipContext(brief.Body, 6000), "approved": brief.Approved != nil}
}

func compactQuestions(questions []planning.Question) []map[string]any {
	if len(questions) > 40 {
		questions = questions[len(questions)-40:]
	}
	out := make([]map[string]any, 0, len(questions))
	for _, question := range questions {
		out = append(out, map[string]any{"id": question.ID, "prompt": clipContext(question.Prompt, 1000), "answer": clipContext(question.Answer, 1200), "answered": question.Answered != nil})
	}
	return out
}

func compactResearch(reports []planning.ResearchReport) []map[string]any {
	out := make([]map[string]any, 0, len(reports))
	for _, report := range reports {
		sources := report.Sources
		if len(sources) > 12 {
			sources = sources[:12]
		}
		compactSources := make([]map[string]any, 0, len(sources))
		for _, source := range sources {
			compactSources = append(compactSources, map[string]any{"uri": clipContext(source.URI, 500), "title": clipContext(source.Title, 300), "notes": clipContext(source.Notes, 500)})
		}
		out = append(out, map[string]any{"scope": clipContext(report.Scope, 300), "summary": clipContext(report.Summary, 5000), "sources": compactSources, "complete": report.Complete})
	}
	return out
}

func clipContext(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "..."
}

type projectTool struct{ provider Provider }

func (projectTool) Name() string { return "lifecycle.project" }
func (projectTool) Description() string {
	return "Start, define, approve, or explicitly complete a project."
}
func (projectTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Advance project definition", map[string]any{
		"action": map[string]any{"type": "string", "enum": []string{"start", "add_question", "answer_question", "save_brief", "approve", "complete"}},
		"name":   map[string]any{"type": "string"}, "profile": map[string]any{"type": "string"},
		"prompt": map[string]any{"type": "string"}, "question_id": map[string]any{"type": "string"},
		"answer": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"},
		"confirmation":    map[string]any{"type": "string"},
		"idempotency_key": map[string]any{"type": "string"},
	}, []string{"action"})
}
func (t projectTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string `json:"action"`
		Name           string `json:"name"`
		Profile        string `json:"profile"`
		Prompt         string `json:"prompt"`
		QuestionID     string `json:"question_id"`
		Answer         string `json:"answer"`
		Body           string `json:"body"`
		Confirmation   string `json:"confirmation"`
		IdempotencyKey string `json:"idempotency_key"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	switch in.Action {
	case "start":
		if err := authorizeAction(ctx, service, actor, planning.ActionStartProject); err != nil {
			return failed(err)
		}
		return encodeCall(service.StartProject(ctx, planning.StartProjectInput{Name: in.Name, Profile: in.Profile, IdempotencyKey: in.IdempotencyKey}))
	case "add_question":
		if err := authorizeAction(ctx, service, actor, planning.ActionAddOrAnswerQuestion, planning.ActionSaveBrief); err != nil {
			return failed(err)
		}
		return encodeCall(service.AddQuestion(ctx, planning.QuestionInput{Prompt: in.Prompt, IdempotencyKey: in.IdempotencyKey}))
	case "answer_question":
		action, err := authorizedAction(ctx, service, actor, planning.ActionAddOrAnswerQuestion)
		if err != nil {
			return failed(err)
		}
		if action.QuestionID != in.QuestionID {
			return failed(ferr.Lifecycle("scope", "only the pending adaptive question may be answered"))
		}
		return encodeCall(service.AnswerQuestion(ctx, planning.AnswerInput{QuestionID: in.QuestionID, Answer: in.Answer, IdempotencyKey: in.IdempotencyKey}))
	case "save_brief":
		if err := authorizeAction(ctx, service, actor, planning.ActionSaveBrief); err != nil {
			return failed(err)
		}
		return encodeCall(service.SaveBrief(ctx, planning.BriefInput{Body: in.Body, IdempotencyKey: in.IdempotencyKey}))
	case "approve":
		if err := authorizeAction(ctx, service, actor, planning.ActionApproveBrief); err != nil {
			return failed(err)
		}
		return encodeCall(service.ApproveBrief(ctx, actor))
	case "complete":
		if err := authorizeAction(ctx, service, actor, planning.ActionProjectComplete); err != nil {
			return failed(err)
		}
		return encodeCall(service.CompleteProject(ctx, actor))
	default:
		return failed(ferr.Tool("args", "action must be start, add_question, answer_question, save_brief, approve, or complete"))
	}
}

type researchTool struct{ provider Provider }

func (researchTool) Name() string        { return "lifecycle.research" }
func (researchTool) Description() string { return "Record sourced project or milestone research." }
func (researchTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Record research", map[string]any{
		"action":       map[string]any{"type": "string", "enum": []string{"project", "milestone"}},
		"milestone_id": map[string]any{"type": "string"}, "scope": map[string]any{"type": "string"},
		"summary": map[string]any{"type": "string"}, "sources": sourcesSchema(),
		"complete": map[string]any{"type": "boolean"}, "idempotency_key": map[string]any{"type": "string"},
	}, []string{"action", "scope", "summary"})
}
func (t researchTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string            `json:"action"`
		MilestoneID    string            `json:"milestone_id"`
		Scope          string            `json:"scope"`
		Summary        string            `json:"summary"`
		IdempotencyKey string            `json:"idempotency_key"`
		Sources        []planning.Source `json:"sources"`
		Complete       bool              `json:"complete"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	input := planning.ResearchInput{MilestoneID: in.MilestoneID, Scope: in.Scope, Summary: in.Summary, Sources: in.Sources, Complete: in.Complete, IdempotencyKey: in.IdempotencyKey}
	switch in.Action {
	case "project":
		if err := authorizeAction(ctx, service, actor, planning.ActionRecordProjectResearch); err != nil {
			return failed(err)
		}
		return encodeCall(service.RecordResearch(ctx, input))
	case "milestone":
		action, err := authorizedAction(ctx, service, actor, planning.ActionRecordMilestoneResearch)
		if err != nil {
			return failed(err)
		}
		if action.MilestoneID != in.MilestoneID {
			return failed(ferr.Lifecycle("scope", "research must target the active milestone"))
		}
		return encodeCall(service.RecordMilestoneResearch(ctx, input))
	default:
		return failed(ferr.Tool("args", "action must be project or milestone"))
	}
}

type backlogTool struct{ provider Provider }

func (backlogTool) Name() string { return "lifecycle.backlog" }
func (backlogTool) Description() string {
	return "Draft, revise, or explicitly approve lifecycle-owned backlog content."
}
func (backlogTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Manage backlog proposals", map[string]any{
		"action": map[string]any{"type": "string", "enum": []string{"draft", "update", "approve"}},
		"items":  map[string]any{"type": "array", "items": backlogItemSchema(), "minItems": 1},
		"item":   backlogItemSchema(), "batch_id": map[string]any{"type": "string"},
		"confirmation": map[string]any{"type": "string"}, "idempotency_key": map[string]any{"type": "string"},
	}, []string{"action"})
}
func (t backlogTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string                 `json:"action"`
		IdempotencyKey string                 `json:"idempotency_key"`
		Items          []planning.BacklogItem `json:"items"`
		Item           planning.BacklogItem   `json:"item"`
		BatchID        string                 `json:"batch_id"`
		Confirmation   string                 `json:"confirmation"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	switch in.Action {
	case "draft":
		if err := authorizeAction(ctx, service, actor, planning.ActionDraftBacklog); err != nil {
			return failed(err)
		}
		return encodeCall(service.DraftBacklog(ctx, planning.BacklogDraftInput{Items: in.Items, IdempotencyKey: in.IdempotencyKey}))
	case "update":
		if err := authorizeAction(ctx, service, actor, planning.ActionApproveBacklog); err != nil {
			return failed(err)
		}
		return encodeCall(service.UpdateBacklog(ctx, in.Item))
	case "approve":
		action, err := authorizedAction(ctx, service, actor, planning.ActionApproveBacklog)
		if err != nil {
			return failed(err)
		}
		if action.BatchID == "" || in.BatchID != "" && action.BatchID != in.BatchID {
			return failed(ferr.Lifecycle("scope", "only the pending backlog batch may be approved"))
		}
		return encodeCall(service.ApproveBacklog(ctx, planning.BacklogApprovalInput{BatchID: action.BatchID, Actor: actor, IdempotencyKey: in.IdempotencyKey}))
	default:
		return failed(ferr.Tool("args", "action must be draft, update, or approve"))
	}
}

type milestoneTool struct{ provider Provider }

func (milestoneTool) Name() string { return "lifecycle.milestone" }
func (milestoneTool) Description() string {
	return "Propose, confirm, resolve, or cancel a milestone."
}
func (milestoneTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Propose or create a milestone", map[string]any{
		"action":          map[string]any{"type": "string", "enum": []string{"propose", "confirm", "resolve", "cancel"}},
		"proposal":        milestoneSchema(),
		"proposal_id":     map[string]any{"type": "string"},
		"milestone_id":    map[string]any{"type": "string"},
		"confirmation":    map[string]any{"type": "string"},
		"idempotency_key": map[string]any{"type": "string"},
	}, []string{"action"})
}
func (t milestoneTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string                     `json:"action"`
		Proposal       planning.MilestoneProposal `json:"proposal"`
		ProposalID     string                     `json:"proposal_id"`
		MilestoneID    string                     `json:"milestone_id"`
		Confirmation   string                     `json:"confirmation"`
		IdempotencyKey string                     `json:"idempotency_key"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	switch in.Action {
	case "propose":
		if err := authorizeAction(ctx, service, actor, planning.ActionCreateMilestone); err != nil {
			return failed(err)
		}
		in.Proposal.IdempotencyKey = in.IdempotencyKey
		return encodeCall(service.ProposeMilestone(ctx, in.Proposal))
	case "confirm":
		action, err := authorizedAction(ctx, service, actor, planning.ActionCreateMilestone)
		if err != nil {
			return failed(err)
		}
		if action.ProposalID == "" || action.ProposalID != in.ProposalID {
			return failed(ferr.Lifecycle("scope", "only the current milestone proposal may be confirmed"))
		}
		return encodeCall(service.ConfirmMilestone(ctx, in.ProposalID, actor))
	case "resolve":
		action, err := authorizedAction(ctx, service, actor, planning.ActionResolveBlocker)
		if err != nil {
			return failed(err)
		}
		milestoneID := in.MilestoneID
		if milestoneID == "" {
			milestoneID = action.MilestoneID
		}
		if action.MilestoneID != milestoneID {
			return failed(ferr.Lifecycle("scope", "only the active blocked milestone may be resolved"))
		}
		return encodeCall(service.ResolveBlocker(ctx, milestoneID, actor))
	case "cancel":
		if in.Confirmation != "cancel" {
			return failed(ferr.Lifecycle("confirmation_required", "milestone cancellation requires explicit confirmation"))
		}
		if !actor.Human {
			return failed(ferr.Lifecycle("human_required", "milestone cancellation must be initiated by a human"))
		}
		active, err := service.ActiveMilestone(ctx)
		if err != nil {
			return failed(err)
		}
		milestoneID := in.MilestoneID
		if milestoneID == "" && active != nil {
			milestoneID = active.ID
		}
		if active == nil || active.ID != milestoneID {
			return failed(ferr.Lifecycle("scope", "only the active milestone may be cancelled"))
		}
		return encodeCall(service.CancelMilestone(ctx, milestoneID, actor))
	default:
		return failed(ferr.Tool("args", "action must be propose, confirm, resolve, or cancel"))
	}
}

type roadmapTool struct{ provider Provider }

func (roadmapTool) Name() string { return "lifecycle.roadmap" }
func (roadmapTool) Description() string {
	return "Save or explicitly approve a versioned milestone phase roadmap."
}
func (roadmapTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Save milestone roadmap", map[string]any{
		"action":          map[string]any{"type": "string", "enum": []string{"save", "approve"}},
		"milestone_id":    map[string]any{"type": "string"},
		"phases":          map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}}, "required": []string{"title"}}, "minItems": 1},
		"confirmation":    map[string]any{"type": "string"},
		"idempotency_key": map[string]any{"type": "string"},
	}, nil)
}
func (t roadmapTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		planning.RoadmapInput
		Action       string `json:"action"`
		Confirmation string `json:"confirmation"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	if in.Action == "approve" {
		action, err := authorizedAction(ctx, service, actor, planning.ActionApproveRoadmap)
		if err != nil {
			return failed(err)
		}
		if action.MilestoneID == "" || in.MilestoneID != "" && action.MilestoneID != in.MilestoneID {
			return failed(ferr.Lifecycle("scope", "only the active milestone roadmap may be approved"))
		}
		return encodeCall(service.ApproveRoadmap(ctx, action.MilestoneID, actor))
	}
	action, err := authorizedAction(ctx, service, actor, planning.ActionSaveRoadmap)
	if err != nil {
		return failed(err)
	}
	if action.MilestoneID != in.MilestoneID {
		return failed(ferr.Lifecycle("scope", "roadmap must target the active milestone"))
	}
	return encodeCall(service.SaveRoadmap(ctx, in.RoadmapInput))
}

type phaseTool struct{ provider Provider }

func (phaseTool) Name() string        { return "lifecycle.phase" }
func (phaseTool) Description() string { return "Fully task-plan only the next roadmap phase." }
func (phaseTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Plan the next phase", map[string]any{
		"milestone_id": map[string]any{"type": "string"}, "phase_id": map[string]any{"type": "string"},
		"tasks":           map[string]any{"type": "array", "items": plannedTaskSchema(), "minItems": 1},
		"idempotency_key": map[string]any{"type": "string"},
	}, []string{"milestone_id", "tasks"})
}
func (t phaseTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[planning.PhasePlan](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	action, err := authorizedAction(ctx, service, actor, planning.ActionPlanNextPhase)
	if err != nil {
		return failed(err)
	}
	if action.MilestoneID != in.MilestoneID || in.PhaseID != "" && action.PhaseID != in.PhaseID {
		return failed(ferr.Lifecycle("scope", "only the next active milestone phase may be planned"))
	}
	return encodeCall(service.PlanNextPhase(ctx, in))
}

type taskTool struct{ provider Provider }

func (taskTool) Name() string { return "lifecycle.task" }
func (taskTool) Description() string {
	return "Claim one dependency-ready task. Use lifecycle.loop for required checks. Settle directly only when no checks apply."
}
func (taskTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Advance one execution attempt", map[string]any{
		"action":     map[string]any{"type": "string", "enum": []string{"claim", "settle"}},
		"attempt_id": map[string]any{"type": "string"}, "summary": map[string]any{"type": "string"},
		"evidence": evidenceSchema(), "idempotency_key": map[string]any{"type": "string"},
	}, []string{"action"})
}
func (t taskTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string              `json:"action"`
		AttemptID      string              `json:"attempt_id"`
		Summary        string              `json:"summary"`
		IdempotencyKey string              `json:"idempotency_key"`
		Evidence       []planning.Evidence `json:"evidence"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	switch in.Action {
	case "claim":
		if err := authorizeAction(ctx, service, actor, planning.ActionClaimTask); err != nil {
			return failed(err)
		}
		claimed, err := service.ClaimNextTask(ctx, actor)
		if err != nil {
			return failed(err)
		}
		if claimed == nil {
			return failed(ferr.Lifecycle("claim", "no dependency-ready task was claimed"))
		}
		return encoded(claimed)
	case "settle":
		action, err := authorizedAction(ctx, service, actor, planning.ActionSettleAttempt)
		if err != nil {
			return failed(err)
		}
		if action.AttemptID != in.AttemptID {
			return failed(ferr.Lifecycle("scope", "only the caller-owned attempt may be settled"))
		}
		return encodeCall(service.SettleAttempt(ctx, actor, planning.AttemptSettlement{AttemptID: in.AttemptID, Summary: in.Summary, Evidence: in.Evidence, IdempotencyKey: in.IdempotencyKey}))
	default:
		return failed(ferr.Tool("args", "action must be claim or settle"))
	}
}

type checksTool struct {
	provider Provider
	catalog  *specloop.Catalog
}

func (checksTool) Name() string { return "lifecycle.checks" }
func (checksTool) Description() string {
	return "Re-run named verify-stage argv through the produce runner."
}
func (checksTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Run verify-stage checks", map[string]any{
		"action":       map[string]any{"type": "string", "enum": []string{"task", "milestone"}},
		"task_id":      map[string]any{"type": "string"},
		"milestone_id": map[string]any{"type": "string"},
	}, []string{"action"})
}

// CheckReport carries the authorized target through the verification graph.
type CheckReport struct {
	TaskID      string              `json:"task_id,omitempty"`
	MilestoneID string              `json:"milestone_id,omitempty"`
	AllPass     bool                `json:"all_pass"`
	AllRan      bool                `json:"all_ran"`
	Skipped     bool                `json:"skipped"`
	Evidence    []planning.Evidence `json:"evidence"`
}

func (r CheckReport) Matches(a planning.NextAction) bool {
	switch a.Kind {
	case planning.ActionVerifyTask:
		return r.TaskID != "" && r.TaskID == a.TaskID && r.MilestoneID == ""
	case planning.ActionValidateMilestone:
		return r.MilestoneID != "" && r.MilestoneID == a.MilestoneID && r.TaskID == ""
	}
	return false
}

func (t checksTool) Execute(ctx context.Context, raw json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action      string `json:"action"`
		TaskID      string `json:"task_id"`
		MilestoneID string `json:"milestone_id"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	var checks []planning.PlannedCheck
	out := CheckReport{Evidence: []planning.Evidence{}}
	switch in.Action {
	case "task":
		action, err := authorizedAction(ctx, service, actor, planning.ActionVerifyTask)
		if err != nil {
			return failed(err)
		}
		if action.TaskID != in.TaskID {
			return failed(ferr.Lifecycle("scope", "only the next implemented task may be checked"))
		}
		task, err := taskWithChecks(ctx, service, action)
		if err != nil {
			return failed(err)
		}
		out.TaskID = action.TaskID
		checks, err = specloop.Union(t.catalog.ForStage("verify"), task.Checks)
		if err != nil {
			return failed(err)
		}
	case "milestone":
		action, err := authorizedAction(ctx, service, actor, planning.ActionValidateMilestone)
		if err != nil {
			return failed(err)
		}
		if action.MilestoneID != in.MilestoneID {
			return failed(ferr.Lifecycle("scope", "checks must target the active milestone"))
		}
		out.MilestoneID = action.MilestoneID
		checks = t.catalog.ForStage("verify")
	default:
		return failed(ferr.Tool("args", "action must be task or milestone"))
	}
	var counts tool.CheckSummary
	out.Skipped = len(checks) == 0
	if !out.Skipped {
		report := specloop.RunChecks(ctx, rt, checks)
		counts = report.Counts
		out.AllPass, out.AllRan = report.AllPass, report.AllRan
		out.Evidence = append(out.Evidence, report.Evidence...)
	}
	result, err := encoded(map[string]any{"check_report": out})
	result.Checks = &counts
	return result, err
}

type verifyTool struct {
	provider Provider
	catalog  *specloop.Catalog
}

func (verifyTool) Name() string        { return "lifecycle.verify" }
func (verifyTool) Description() string { return "Record task verification or milestone validation." }
func (verifyTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Record technical verification", map[string]any{
		"action":  map[string]any{"type": "string", "enum": []string{"task", "milestone"}},
		"task_id": map[string]any{"type": "string"}, "milestone_id": map[string]any{"type": "string"},
		"verdict": map[string]any{"type": "string", "enum": []string{"pass", "fail", "blocked"}},
		"notes":   map[string]any{"type": "string"}, "evidence": evidenceSchema(),
		"idempotency_key": map[string]any{"type": "string"},
		"check_report": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string"}, "milestone_id": map[string]any{"type": "string"},
				"all_pass": map[string]any{"type": "boolean"},
				"all_ran":  map[string]any{"type": "boolean"},
				"skipped":  map[string]any{"type": "boolean"},
				"evidence": evidenceSchema(),
			},
		},
	}, []string{"action", "verdict"})
}
func (t verifyTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	in, err := decode[struct {
		Action         string              `json:"action"`
		TaskID         string              `json:"task_id"`
		MilestoneID    string              `json:"milestone_id"`
		Notes          string              `json:"notes"`
		IdempotencyKey string              `json:"idempotency_key"`
		Verdict        planning.Verdict    `json:"verdict"`
		Evidence       []planning.Evidence `json:"evidence"`
		CheckReport    *CheckReport        `json:"check_report"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	var action planning.NextAction
	switch in.Action {
	case "task":
		action, err = authorizedAction(ctx, service, actor, planning.ActionVerifyTask)
		if err != nil {
			return failed(err)
		}
		if action.TaskID != in.TaskID {
			return failed(ferr.Lifecycle("scope", "only the next implemented task may be verified"))
		}
	case "milestone":
		action, err = authorizedAction(ctx, service, actor, planning.ActionValidateMilestone)
		if err != nil {
			return failed(err)
		}
		if action.MilestoneID != in.MilestoneID {
			return failed(ferr.Lifecycle("scope", "validation must target the active milestone"))
		}
	default:
		return failed(ferr.Tool("args", "action must be task or milestone"))
	}
	if in.Verdict == planning.VerdictPass {
		required, err := requiredVerifyChecks(ctx, service, t.catalog, in.Action, action)
		if err != nil {
			return failed(err)
		}
		if in.CheckReport != nil && !in.CheckReport.Matches(action) {
			return failed(ferr.Lifecycle("checks", "verify-stage checks missing, unrun, or failed for this target"))
		}
		if len(required) > 0 && (in.CheckReport == nil || in.CheckReport.Skipped || !in.CheckReport.AllRan || !in.CheckReport.AllPass) {
			return failed(ferr.Lifecycle("checks", "verify-stage checks missing, unrun, or failed"))
		}
	}
	if in.Action == "task" {
		return encodeCall(service.RecordVerification(ctx, actor, planning.VerificationInput{TaskID: in.TaskID, Verdict: in.Verdict, Notes: in.Notes, Evidence: in.Evidence, IdempotencyKey: in.IdempotencyKey}))
	}
	return encodeCall(service.RecordMilestoneValidation(ctx, actor, planning.MilestoneValidationInput{MilestoneID: in.MilestoneID, Verdict: in.Verdict, Notes: in.Notes, Evidence: in.Evidence, IdempotencyKey: in.IdempotencyKey}))
}

func requiredVerifyChecks(ctx context.Context, service planning.API, catalog *specloop.Catalog, actionKind string, action planning.NextAction) ([]planning.PlannedCheck, error) {
	switch actionKind {
	case "task":
		task, err := taskWithChecks(ctx, service, action)
		if err != nil {
			return nil, err
		}
		return specloop.Union(catalog.ForStage("verify"), task.Checks)
	case "milestone":
		return catalog.ForStage("verify"), nil
	default:
		return nil, ferr.Tool("args", "action must be task or milestone")
	}
}

func taskWithChecks(ctx context.Context, service planning.API, action planning.NextAction) (planning.Task, error) {
	tasks, err := service.ListTasks(ctx, action.PhaseID)
	if err != nil {
		return planning.Task{}, err
	}
	for _, candidate := range tasks {
		if candidate.ID == action.TaskID {
			return candidate, nil
		}
	}
	return planning.Task{}, ferr.Lifecycle("scope", "only the next implemented task may be checked")
}

type uatTool struct{ provider Provider }

func (uatTool) Name() string        { return "lifecycle.uat" }
func (uatTool) Description() string { return "Record legacy human milestone acceptance." }
func (uatTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Record milestone UAT", map[string]any{
		"milestone_id": map[string]any{"type": "string"},
		"outcome":      map[string]any{"type": "string", "enum": []string{"accepted", "rejected", "blocked"}},
		"notes":        map[string]any{"type": "string"},
		"decision":     map[string]any{"type": "string", "description": "Outcome followed by required notes"},
	}, nil)
}
func (t uatTool) Execute(ctx context.Context, raw json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	actor, err := actorFromContext(ctx)
	if err != nil {
		return failed(err)
	}
	if !actor.Human {
		return failed(ferr.Lifecycle("human_required", "UAT must be recorded by a human; use /uat <outcome> <notes>"))
	}
	in, err := decode[struct {
		MilestoneID string `json:"milestone_id"`
		Outcome     string `json:"outcome"`
		Notes       string `json:"notes"`
		Decision    string `json:"decision"`
	}](raw)
	if err != nil {
		return failed(err)
	}
	if in.Outcome == "" && in.Decision != "" {
		parts := strings.Fields(in.Decision)
		if len(parts) > 0 {
			in.Outcome = parts[0]
			in.Notes = strings.TrimSpace(strings.TrimPrefix(in.Decision, parts[0]))
		}
	}
	service, err := t.provider(ctx)
	if err != nil {
		return failed(err)
	}
	action, err := authorizedAction(ctx, service, actor, planning.ActionRecordUAT)
	if err != nil {
		return failed(err)
	}
	if in.MilestoneID != "" && action.MilestoneID != in.MilestoneID {
		return failed(ferr.Lifecycle("scope", "UAT must target the active milestone"))
	}
	return encodeCall(service.RecordUAT(ctx, planning.UATResult{MilestoneID: in.MilestoneID, Actor: actor, Outcome: in.Outcome, Notes: in.Notes}))
}

func actorFromContext(ctx context.Context) (planning.Actor, error) {
	principal, err := authz.RequirePrincipal(ctx)
	if err != nil {
		return planning.Actor{}, ferr.Lifecycle("principal", err.Error())
	}
	return planning.Actor{RunID: principal.RunID, SessionID: principal.SessionID, AgentID: principal.AgentID, Human: principal.Human}, nil
}

func authorizeAction(ctx context.Context, service planning.API, actor planning.Actor, allowed ...planning.ActionKind) error {
	_, err := authorizedAction(ctx, service, actor, allowed...)
	return err
}

func authorizedAction(ctx context.Context, service planning.API, actor planning.Actor, allowed ...planning.ActionKind) (planning.NextAction, error) {
	action, err := service.NextAction(ctx, actor)
	if err != nil {
		return planning.NextAction{}, err
	}
	for _, kind := range allowed {
		if action.Kind == kind {
			return action, nil
		}
	}
	return planning.NextAction{}, ferr.Lifecycle("not_authorized", fmt.Sprintf("next action is %s", action.Kind))
}

func decode[T any](raw json.RawMessage) (T, error) {
	in, err := tool.Decode[T](raw)
	if err != nil {
		return in, ferr.Tool("args", err.Error())
	}
	return in, nil
}

func encodeCall[T any](value T, err error) (tool.Result, error) {
	if err != nil {
		return failed(err)
	}
	return encoded(value)
}

func evidenceSchema() map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{
		"type": "object", "properties": map[string]any{
			"kind": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"},
			"uri": map[string]any{"type": "string"}, "acceptance_criterion_id": map[string]any{"type": "string"},
		}, "required": []string{"kind", "content"},
	}}
}

func sourcesSchema() map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{
		"type": "object", "properties": map[string]any{
			"uri": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"}, "notes": map[string]any{"type": "string"},
		}, "required": []string{"uri"},
	}}
}

func backlogItemSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"id": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"},
		"notes": map[string]any{"type": "string"}, "area": map[string]any{"type": "string"},
	}, "required": []string{"title"}}
}

func milestoneSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"title": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"},
		"done_when":        map[string]any{"type": "string"},
		"backlog_item_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1},
		"idempotency_key":  map[string]any{"type": "string"},
	}, "required": []string{"title", "done_when", "backlog_item_ids"}}
}

func plannedTaskSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"title": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"},
		"depends_on_positions": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1}},
		"acceptance_criteria":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1},
		"checks": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"name":    map[string]any{"type": "string"},
				"command": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1},
			}, "required": []string{"name", "command"},
		}},
	}, "required": []string{"title", "acceptance_criteria"}}
}

func encoded(value any) (tool.Result, error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return failed(fmt.Errorf("encode Prime Directive result: %w", err))
	}
	return tool.Result{Content: string(raw), Data: raw}, nil
}

func failed(err error) (tool.Result, error) {
	return tool.Result{Content: err.Error(), IsError: true}, err
}
