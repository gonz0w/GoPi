package gui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/event"
	"forge/internal/fsx"
	"forge/internal/planning"
	"forge/internal/project"

	"gioui.org/font"
	"gioui.org/layout"
)

type inspectorRow struct{ section, title, status string }

func inspectorText(s string) string { return fsx.Clip(strings.TrimSpace(event.SanitizeText(s)), 240) }

// Preserve first appearance of actors, and operation order inside each actor.
func groupActors(items []*activityItem) {
	order := map[string]int{}
	for _, v := range items {
		if _, ok := order[v.Actor]; !ok {
			order[v.Actor] = len(order)
		}
	}
	slices.SortStableFunc(items, func(a, b *activityItem) int { return order[a.Actor] - order[b.Actor] })
}

func (a *App) invalidateProject() {
	a.workCache = nil
	a.plan = nil
	a.projectEpoch++
	a.projectLoaded = false
	a.projectErr = ""
	a.project = projectSnapshot{}
}

func (a *App) refreshProjectAsync() {
	if a.projectLoading || a.rt == nil {
		return
	}
	a.invalidateProject()
	epoch, session, rt := a.projectEpoch, a.SessionID(), a.rt
	a.projectLoading = true
	a.worker(func(ctx context.Context) {
		var snap projectSnapshot
		var err error
		ws := rt.Cfg.Runtime.Workspace
		if project.Initialized(ws) {
			// Opening the planning service can create a database. Do not initialize one for display.
			if _, statErr := os.Stat(filepath.Join(project.Dir(ws), "workflow.db")); statErr == nil {
				var svc planning.API
				svc, err = rt.PlanningService(ctx)
				if err == nil {
					snap, err = loadProject(ctx, svc)
				}
			} else if !os.IsNotExist(statErr) {
				err = statErr
			}
		}
		if err == nil {
			snap.rows = snap.projectRows()
		}
		a.post(func() { a.finishProject(epoch, session, snap, err) })
	})
}

func loadProject(ctx context.Context, svc planning.API) (p projectSnapshot, err error) {
	if p.Report, err = svc.Status(ctx); err != nil || p.Report.Project == nil {
		return
	}
	p.reviewer, _ = svc.(roadmapReviewer)
	if p.Milestones, err = svc.ListMilestones(ctx); err != nil {
		return
	}
	if p.Backlog, err = svc.ListBacklog(ctx); err != nil {
		return
	}
	if reader, ok := svc.(interface {
		GraphSnapshot(context.Context) (planning.GraphSnapshot, error)
	}); ok {
		if p.Graph, err = reader.GraphSnapshot(ctx); err != nil {
			return
		}
	}
	if m := p.Report.ActiveMilestone; m != nil {
		if p.Phases, err = svc.ListPhases(ctx, m.ID); err != nil {
			return
		}
		for _, phase := range p.Phases {
			tasks, e := svc.ListTasks(ctx, phase.ID)
			if e != nil {
				return p, e
			}
			p.Tasks = append(p.Tasks, tasks...)
		}
	}
	return
}

func (a *App) finishProject(epoch uint64, session string, snap projectSnapshot, err error) {
	a.workCache = nil
	a.projectLoading = false
	if epoch != a.projectEpoch || session != a.SessionID() {
		return
	}
	if err != nil {
		a.projectErr = "Project state unavailable. Refresh to retry."
		return
	}
	a.project = snap
	a.projectLoaded = true
}

func (p projectSnapshot) projectRows() []inspectorRow {
	var out []inspectorRow
	add := func(section, title, status string) {
		out = append(out, inspectorRow{section, inspectorText(title), inspectorText(status)})
	}
	if v := p.Report.Project; v != nil {
		add("PROJECT", v.Name, string(v.Status))
	} else {
		add("PROJECT", "No project yet. Start with /init or /project.", "")
		return out
	}
	for _, m := range p.Milestones {
		add("MILESTONE", m.Title, string(m.Status))
	}
	for _, b := range p.Backlog {
		add("BACKLOG", b.Title, string(b.Status))
	}
	for _, ph := range p.Phases {
		add("PHASE", ph.Title, string(ph.Status))
	}
	names := map[string]string{}
	for _, task := range p.Graph.Tasks {
		names[task.ID] = task.Title
		add("TASK", task.Title, task.Status)
		if task.Status == string(planning.TaskBlocked) {
			reason := strings.Join(task.DependsOn, ", ")
			if reason == "" {
				reason = "See project decisions"
			}
			add("BLOCKER", task.Title+" · "+reason, "")
		}
	}
	for _, v := range p.Graph.Criteria {
		add("REQUIREMENT", names[v.TaskID]+" · "+v.Label, "")
	}
	for _, v := range p.Graph.Journal {
		if v.Reason != "" {
			add("DECISION", v.EntityType+" "+v.EntityID+" · "+v.Reason, v.ToStatus)
		}
	}
	for _, v := range p.Graph.Evidence {
		add("EVIDENCE", names[v.TaskID]+" · "+v.ID, v.Kind)
	}
	return out
}

func (a *App) workRows() []inspectorRow {
	rows := []inspectorRow{}
	add := func(section, title, status string) {
		rows = append(rows, inspectorRow{section, inspectorText(title), inspectorText(status)})
	}
	objective := "Start a task in chat."
	for i := len(a.blocks) - 1; i >= 0; i-- {
		b := &a.blocks[i]
		if b.Kind == "user" || b.Kind == "workflow" {
			objective = inspectorText(b.Text)
			if objective == "" {
				objective = inspectorText(b.Title)
			}
			break
		}
	}
	add("OBJECTIVE", objective, "")
	next := "No project action recorded."
	if a.projectLoading {
		next = "Checking project…"
	} else if a.projectErr != "" {
		next = a.projectErr
	} else if k := a.project.Report.NextAction.Kind; k != "" {
		next = strings.ReplaceAll(string(k), "_", " ")
	}
	action := a.project.Report.NextAction
	if action.TaskID != "" {
		next += " · " + action.TaskID
	}
	add("NEXT PROJECT ACTION", next, "")
	for _, task := range a.project.Tasks {
		if task.Status == planning.TaskBlocked || task.Status == planning.TaskClaimed || task.Status == planning.TaskRework {
			add("PROJECT TASK", inspectorText(task.Title), string(task.Status))
			if len(rows) >= 8 {
				break
			}
		}
	}
	var steps []inspectorRow
	for i := len(a.activities) - 1; i >= 0 && len(steps) < 8; i-- {
		v := &a.activities[i]
		if v.Kind != "tool" && v.NodeID == "" && v.Kind != "agent" && v.Kind != "error" {
			continue
		}
		title := v.Title
		if v.Actor != "" && v.Actor != title {
			title = v.Actor + " · " + title
		}
		steps = append(steps, inspectorRow{"RECENT STEP", inspectorText(title), v.Status})
	}
	slices.Reverse(steps)
	rows = append(rows, steps...)
	evidence, outputs := 0, 0
	for i := len(a.blocks) - 1; i >= 0 && (outputs < 6 || evidence < 3); i-- {
		c := a.blocks[i].artifact
		if c == nil {
			continue
		}
		r := c.receipt
		switch r.Kind {
		case "checks", "verification", "validation":
			if evidence < 3 {
				add("SESSION VERIFICATION", c.title+" · "+shortRunID(c.turn), r.Status)
				evidence++
			}
		default:
			if outputs < 6 {
				add("SESSION OUTPUT", c.title+" · "+shortRunID(c.turn), r.Status)
				outputs++
			}
		}
	}
	if evidence == 0 {
		add("SESSION VERIFICATION", "No recorded verification.", "")
	}
	return rows
}

func (a *App) layoutWorkPanel(gtx layout.Context) layout.Dimensions {
	if a.projectReload.Clicked(gtx) || (!a.projectLoaded && a.projectErr == "" && !a.projectLoading) {
		a.refreshProjectAsync()
	}
	work := a.inspectorTab == inspectorWork
	var rows []inspectorRow
	var extras []layout.FlexChild
	heading := "Project lifecycle"
	if work {
		heading = "Current work"
		if a.workCache == nil {
			a.workCache = a.workRows()
		}
		rows = a.workCache
	} else if a.projectLoading {
		heading = "Loading project…"
	} else if a.projectErr != "" {
		rows = []inspectorRow{{"PROJECT", a.projectErr, ""}}
	} else {
		rows = a.project.rows
		extras = a.projectSummaryChildren(a.project.Report.Summary)
		launch := a.launchItems()
		a.ensureClicks(&a.launchClk, len(launch))
		for i, item := range launch {
			extras = append(extras, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if a.launchClk[i].Clicked(gtx) {
					a.command(item.Slash)
				}
				return a.button(gtx, &a.launchClk[i], btnSoft, strings.TrimSpace(item.Slash+"  "+item.Hint), a.pal.Sidebar, a.pal.Accent)
			}))
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, a.pal.Fg, heading, font.Medium, 1) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &a.projectReload, btnGhost, "Refresh", a.pal.Sidebar, a.pal.Muted)
				}))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !work || !a.projectLoaded || len(a.project.Phases) == 0 {
				return layout.Dimensions{}
			}
			if a.planOpen.Clicked(gtx) {
				a.plan = newPlanReview(a.project)
			}
			return a.button(gtx, &a.planOpen, btnSoft, planLabel(a.project), a.pal.Sidebar, a.pal.Accent)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return materialList(a, gtx, len(rows)+len(extras), func(gtx layout.Context, i int) layout.Dimensions {
				var child layout.FlexChild
				if i < len(rows) {
					r := rows[i]
					child = inspectorSection(a, r.section, r.title, r.status)
				} else {
					child = extras[i-len(rows)]
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, child)
			})
		}))
}
