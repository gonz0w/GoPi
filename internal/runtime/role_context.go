package runtime

import (
	"context"
	"encoding/json"
	"strings"

	"forge/internal/agent"
	"forge/internal/codeintel"
	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/planning"
	"forge/internal/specloop"
	"forge/internal/tool/lifecycle"
)

// Keep each card on its own line for exact token fitting.
type rolePack struct {
	trimmed bool
	budget  int
	text    strings.Builder
	cards   []codeintel.Card
}

func (p *rolePack) add(line string) bool {
	size := p.text.Len() + len(line)
	if p.text.Len() > 0 {
		size++
	}
	if line == "" || (size+3)/4 > p.budget {
		if line != "" {
			p.trimmed = true
		}
		return false
	}
	if p.text.Len() > 0 {
		p.text.WriteByte('\n')
	}
	p.text.WriteString(line)
	return true
}

func (p *rolePack) remaining() int {
	if p.text.Len() == 0 {
		return p.budget
	}
	return p.budget - (p.text.Len()+4)/4
}

func (p *rolePack) criterion(kind, id, description string) {
	data, _ := json.Marshal(map[string]string{kind: id, "criterion": event.SanitizeText(description)})
	p.add(string(data))
}

func (p *rolePack) include(cards []codeintel.Card, err error) {
	if err != nil {
		return
	}
	for _, c := range cards {
		if p.add(c.Text()) {
			p.cards = append(p.cards, c)
		}
	}
}

// These roles never fall back to an unrelated graph neighborhood.
func (rt *Runtime) roleContext(ctx context.Context, ag agent.Agent, budget int, trimmed *bool) (string, []codeintel.Card, bool) {
	p := rolePack{budget: budget}
	locator := codeintel.Locator{Catalog: rt.Intel, Allow: func(path string) bool {
		return rt.Policies != nil && rt.Policies.CheckPath(ag.Policy, path, "read") == nil
	}}
	switch ag.Name {
	case "interviewer":
		card, err := rt.Intel.Interview(ctx, locator.Allow)
		if err == nil {
			data, _ := json.Marshal(card)
			p.add(string(data))
		}
	case "executor":
		task, ok := specloop.ExecutionTask(ctx)
		if !ok {
			return "", nil, true
		}
		query := task.Title + " " + task.Description
		for _, c := range task.AcceptanceCriteria {
			p.criterion("acceptance", c.ID, c.Description)
			query += " " + c.Description
		}
		store, err := rt.knowledgeStore(ctx)
		if err != nil {
			return "", nil, true
		}
		needed, err := store.NeedsRebuild(ctx)
		if err != nil || needed && rt.RebuildKnowledge(ctx) != nil {
			return "", nil, true
		}
		locator = rt.executorLocator(ctx, ag, false)
		locator.Graph = store
		p.include(locator.Locate(ctx, query, p.remaining()))
	case "verifier", "phase-planner", "roadmap-planner", "project-researcher", "milestone-researcher":
		svc, err := rt.planningService(ctx)
		if err != nil {
			return "", nil, true
		}
		action, err := svc.NextAction(ctx, planning.Actor{})
		if err != nil {
			return "", nil, true
		}
		if ag.Name == "verifier" {
			p.verify(ctx, svc, action, locator)
		} else {
			p.plan(ctx, svc, action)
		}
	default:
		return "", nil, false
	}
	*trimmed = p.trimmed
	return p.text.String(), p.cards, true
}

func (p *rolePack) plan(ctx context.Context, svc planning.API, action planning.NextAction) {
	if m, err := svc.ActiveMilestone(ctx); err == nil && m != nil {
		p.criterion("milestone", m.ID, m.Title+" "+m.DoneWhen)
		phases, err := svc.ListPhases(ctx, m.ID)
		if err != nil {
			return
		}
		for _, phase := range phases {
			if action.PhaseID != "" && phase.ID != action.PhaseID {
				continue
			}
			p.criterion("phase", phase.ID, phase.Title+" "+phase.Description)
			tasks, err := svc.ListTasks(ctx, phase.ID)
			if err != nil {
				return
			}
			for _, t := range tasks {
				for _, c := range t.AcceptanceCriteria {
					p.criterion("acceptance", c.ID, c.Description)
				}
			}
		}
	}
	if b, err := svc.CurrentBrief(ctx); err == nil && b != nil {
		p.criterion("brief", b.ID, b.Body)
	}
}

// Check output is untrusted. Include the verdict, check names, exit status
// and evidence digests. Never treat this presentation as authorization.
func (p *rolePack) verify(ctx context.Context, svc planning.API, a planning.NextAction, locator codeintel.Locator) {
	if a.Kind != planning.ActionVerifyTask && a.Kind != planning.ActionValidateMilestone {
		return
	}
	request, ok := graph.AgentOutputFromContext(ctx)
	var report lifecycle.CheckReport
	if !ok || len(request.CheckReport) == 0 || json.Unmarshal(request.CheckReport, &report) != nil || !report.Matches(a) || report.Evidence == nil {
		return
	}
	if report.Skipped {
		if report.AllRan || report.AllPass || len(report.Evidence) > 0 {
			return
		}
	} else if !report.AllRan || !report.AllPass || len(report.Evidence) == 0 {
		return
	}
	data, _ := json.Marshal(map[string]any{"check_report": map[string]bool{"all_pass": report.AllPass, "all_ran": report.AllRan, "skipped": report.Skipped}, "task": a.TaskID, "milestone": a.MilestoneID})
	if !p.add(string(data)) {
		return
	}
	for _, e := range report.Evidence {
		summary, _, _ := strings.Cut(e.Content, "\n")
		line, _ := json.Marshal(map[string]string{"check": event.SanitizeText(summary), "digest": event.SanitizeText(e.URI)})
		if !p.add(string(line)) {
			break
		}
	}
	phaseIDs := []string{a.PhaseID}
	if a.Kind == planning.ActionValidateMilestone {
		phases, err := svc.ListPhases(ctx, a.MilestoneID)
		if err != nil {
			return
		}
		phaseIDs = nil
		for _, phase := range phases {
			phaseIDs = append(phaseIDs, phase.ID)
		}
	}
	var refs []codeintel.Symbol
	for _, id := range phaseIDs {
		tasks, err := svc.ListTasks(ctx, id)
		if err != nil {
			return
		}
		for _, task := range tasks {
			if a.Kind == planning.ActionVerifyTask && task.ID != a.TaskID {
				continue
			}
			for _, ev := range task.Evidence {
				if ev.Kind == "snippet" && ev.AttemptID != "" && ev.TaskID == task.ID && ev.Content != "" && len(refs) < 64 {
					refs = append(refs, codeintel.Symbol{File: ev.URI, Name: ev.Content})
				}
			}
		}
	}
	p.include(locator.Materialize(ctx, refs, p.remaining()))
}
