package gui

import (
	"context"
	"fmt"
	"strings"

	"forge/internal/event"
	"forge/internal/planning"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type roadmapReviewer interface {
	ReviewRoadmap(context.Context, planning.Actor, planning.RoadmapDecision) (planning.Roadmap, error)
}

type planReview struct {
	list                           widget.List
	steps                          []widget.Clickable
	back, approve, submit, request widget.Clickable
	edit                           widget.Editor
	selected                       int
	changing, confirming           bool
}

func newPlanReview(p projectSnapshot) *planReview {
	r := &planReview{steps: make([]widget.Clickable, len(p.Phases)), selected: -1}
	r.list.Axis = layout.Vertical
	return r
}

func planLabel(p projectSnapshot) string {
	if len(p.Phases) == 0 {
		return "No plan"
	}
	stage := "Plan"
	if m := p.Report.ActiveMilestone; m != nil {
		switch m.Status {
		case planning.MilestoneRoadmapReview:
			stage = "Proposal"
		case planning.MilestoneReady:
			stage = "Approved plan"
		case planning.MilestoneExecuting:
			stage = "Execution"
		default:
			stage = string(m.Status)
		}
	}
	return fmt.Sprintf("%s · v%d", stage, p.Phases[0].RoadmapVersion)
}

func (p projectSnapshot) canReview() bool {
	m, action := p.Report.ActiveMilestone, p.Report.NextAction
	if p.reviewer == nil || m == nil || m.Status != planning.MilestoneRoadmapReview || m.ID == "" || action.Kind != planning.ActionApproveRoadmap || action.MilestoneID != m.ID || len(p.Phases) == 0 {
		return false
	}
	for _, phase := range p.Phases {
		if phase.ID == "" || phase.MilestoneID != m.ID || phase.RoadmapVersion <= 0 || phase.RoadmapVersion != p.Phases[0].RoadmapVersion || phase.Status != planning.PhaseSketch {
			return false
		}
		// A reviewer must be able to see the entire proposal.
		if len(phase.Title) > 512 || len(phase.Description) > 4096 || event.SanitizeText(phase.Description) != phase.Description || event.SanitizeText(phase.Title) != phase.Title {
			return false
		}
	}
	return true
}

func (a *App) leavePlan() {
	r := a.plan
	if r != nil && (r.changing || r.confirming) {
		r.changing = false
		r.confirming = false
		r.edit.SetText("")
	} else {
		a.plan = nil
	}
	if a.overlay == overlayInspector {
		a.requestFocus(focusOverlay)
	} else {
		a.requestFocus(focusComposer)
	}
}

func (a *App) decidePlan(r *planReview) {
	p := a.project
	if a.plan != r || a.busy || !a.projectLoaded || !p.canReview() || a.SessionID() == "" || r.confirming == r.changing {
		return
	}
	d := planning.RoadmapDecision{MilestoneID: p.Report.ActiveMilestone.ID, Version: p.Phases[0].RoadmapVersion, Approve: r.confirming}
	if r.changing {
		if r.selected < 0 || r.selected >= len(p.Phases) {
			return
		}
		phase := p.Phases[r.selected]
		d.PhaseID = phase.ID
		d.Description = strings.TrimSpace(r.edit.Text())
		if d.Description == "" || len(d.Description) > 4096 || d.Description == phase.Description || event.SanitizeText(d.Description) != d.Description {
			a.announceWarning("Enter a revised description up to 4 KiB without sensitive text.")
			return
		}
	}
	actor := planning.Actor{AgentID: "local-user", Human: true, SessionID: a.SessionID()}
	ctx, cancel := context.WithCancel(a.ctx)
	a.busy, a.cancel, a.status = true, cancel, "saving roadmap"
	r.confirming, r.changing = false, false
	a.worker(func(context.Context) {
		_, err := p.reviewer.ReviewRoadmap(ctx, actor, d)
		a.post(func() {
			cancel()
			a.cancel, a.busy, a.cancelling, a.status = nil, false, false, "ready"
			if actor.SessionID != a.SessionID() {
				return
			}
			a.plan = nil
			a.invalidateProject()
			a.refreshProjectAsync()
			if err != nil {
				a.announceWarning("Could not confirm the decision. Check the refreshed roadmap.")
			} else if d.Approve {
				a.announceSuccess("Roadmap approved. Execution has not started.")
			} else {
				a.announceSuccess("Saved a new proposal for review.")
			}
		})
	})
}

func (a *App) layoutPlan(gtx layout.Context, r *planReview) layout.Dimensions {
	p := a.project
	if r.back.Clicked(gtx) {
		a.leavePlan()
		return layout.Dimensions{}
	}
	allowed := !a.busy && a.SessionID() != "" && p.canReview()
	if allowed && r.approve.Clicked(gtx) {
		r.confirming = true
	}
	if allowed && r.submit.Clicked(gtx) {
		a.decidePlan(r)
		return layout.Dimensions{}
	}
	back := "Back"
	if r.changing || r.confirming {
		back = "Cancel"
	}
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 14, a.pal.Fg, planLabel(p), font.Medium, 2)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &r.back, btnGhost, back, a.pal.Sidebar, a.pal.Fg)
					}))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if p.Report.ActiveMilestone == nil {
					return layout.Dimensions{}
				}
				return a.label(gtx, 13, a.pal.Secondary, inspectorText(p.Report.ActiveMilestone.Title), font.Medium, 3)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if r.changing {
					ed := material.Editor(a.th, &r.edit, "Proposed step description")
					ed.Color, ed.HintColor, ed.TextSize = a.pal.Fg, a.pal.Muted, 14
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return a.label(gtx, 13, a.pal.Accent, "Replace description · "+inspectorText(p.Phases[r.selected].Title), font.Medium, 3)
						}),
						layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Flexed(1, ed.Layout))
				}
				return material.List(a.th, &r.list).Layout(gtx, len(p.Phases), func(gtx layout.Context, i int) layout.Dimensions {
					return a.layoutPlanStep(gtx, r, i, allowed && !r.confirming)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !allowed {
					return layout.Dimensions{}
				}
				if r.changing {
					return a.button(gtx, &r.submit, btnSoft, "Save proposal", a.pal.Sidebar, a.pal.Accent)
				}
				if r.confirming {
					return a.button(gtx, &r.submit, btnSoft, fmt.Sprintf("Confirm approval of v%d", p.Phases[0].RoadmapVersion), a.pal.Sidebar, a.pal.Accent)
				}
				return a.button(gtx, &r.approve, btnSoft, "Approve roadmap…", a.pal.Sidebar, a.pal.Accent)
			}))
	})
}

func (a *App) layoutPlanStep(gtx layout.Context, r *planReview, i int, allowed bool) layout.Dimensions {
	p := a.project
	phase := p.Phases[i]
	if r.steps[i].Clicked(gtx) {
		if r.selected == i {
			r.selected = -1
		} else {
			r.selected = i
		}
	}
	mark := "›"
	if r.selected == i {
		mark = "−"
	}
	title := fmt.Sprintf("%s %d. %s", mark, i+1, event.SanitizeText(phase.Title))
	lines := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return r.steps[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, a.pal.Fg, title, font.Medium, 0) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 12, a.statusColor(string(phase.Status)), string(phase.Status), font.Medium, 1)
				}))
		})
	})}
	if r.selected == i {
		if phase.Description != "" {
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 13, a.pal.Secondary, event.SanitizeText(phase.Description), font.Normal, 0)
			}))
		}
		for _, task := range p.Tasks {
			if task.PhaseID != phase.ID {
				continue
			}
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.statusColor(string(task.Status)), taskLabel(p, task), font.Normal, 0)
			}))
		}
		if allowed {
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if r.request.Clicked(gtx) {
					r.confirming = false
					r.changing = true
					r.edit.SetText(phase.Description)
				}
				return a.button(gtx, &r.request, btnGhost, "Request changes…", a.pal.Sidebar, a.pal.Accent)
			}))
		}
	}
	return layout.Inset{Top: 6, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
	})
}

func taskLabel(p projectSnapshot, t planning.Task) string {
	mark := "□"
	if t.Status == planning.TaskVerified {
		mark = "✓"
	}
	text := mark + " " + inspectorText(t.Title) + " · " + string(t.Status)
	for _, id := range t.DependsOn {
		dep := id
		for _, v := range p.Tasks {
			if v.ID == id {
				dep = v.Title + " · " + string(v.Status)
				break
			}
		}
		text += "\nRequires " + inspectorText(dep)
	}
	return text
}
