package gui

import (
	"fmt"
	"strings"

	"forge/internal/runtime"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type evidencePanel struct {
	card              *artifactCard
	back, investigate widget.Clickable
	list              widget.List
	rows              []string
	outputs           []*artifactCard
	links             []widget.Clickable
}

func checkCounts(r runtime.Artifact) string {
	s := r.Checks
	return fmt.Sprintf("%d passed · %d failed · %d skipped", s.Passed, s.Failed, s.Skipped)
}

func evidenceRows(c *artifactCard) []string {
	r := c.receipt
	rows := []string{inspectorText(c.title), "Run " + inspectorText(c.turn)}
	if c.title != r.Reference && r.Kind != "pack result" {
		rows = append(rows, inspectorText(r.Reference))
	}
	if r.Producer != "" {
		rows = append(rows, "Producer · "+inspectorText(r.Producer))
	}
	if r.Kind == "checks" {
		switch {
		case r.Checks == nil:
			rows = append(rows, fmt.Sprintf("%d evidence records · breakdown unavailable", r.Evidence))
		case r.Checks.Cancelled:
			rows = append(rows, "Cancelled · counts cover completed outcomes only.")
		case r.Evidence == 0:
			rows = append(rows, "No checks were configured.")
		case r.Checks.Skipped > 0:
			rows = append(rows, "Some checks could not run.")
		}
		if s := r.Checks; s != nil && s.FirstFailure > 0 {
			detail := fmt.Sprintf("First failure · check %d of %d", s.FirstFailure, r.Evidence)
			if s.Name != "" {
				detail += " · " + s.Name
			}
			rows = append(rows, detail)
		}
	}
	if d := r.Decision; d != nil {
		rows = append(rows, "Target · "+d.Target)
		if d.Reason != "" {
			rows = append(rows, "Recorded rationale · "+inspectorText(d.Reason))
		}
		for _, l := range d.Links {
			var refs []string
			if l.ID != "" {
				refs = append(refs, "Evidence "+l.ID)
			}
			if l.Attempt != "" {
				refs = append(refs, "Attempt "+l.Attempt)
			}
			if l.Criterion != "" {
				refs = append(refs, "Criterion "+l.Criterion)
			}
			rows = append(rows, strings.Join(refs, "\n"))
		}
		if len(d.Links) < r.Evidence {
			rows = append(rows, fmt.Sprintf("Showing references for %d of %d records.", len(d.Links), r.Evidence))
		}
	}
	if r.Kind == "verification" || r.Kind == "validation" {
		if r.Decision == nil || r.Decision.Reason == "" {
			rows = append(rows, "Rationale unavailable.")
		}
		if r.Evidence == 0 {
			rows = append(rows, "No evidence references in this receipt.")
		}
	}
	return rows
}

func (a *App) openEvidence(c *artifactCard) {
	if c == nil || a.cards[c.id] != c {
		return
	}
	a.openInspector(inspectorActivity)
	p := &evidencePanel{card: c, rows: evidenceRows(c)}
	p.list.Axis = layout.Vertical
	if c.receipt.Kind == "pack result" {
		runs := map[string]bool{c.turn: true}
		for _, act := range a.activities {
			if act.ParentRunID == c.turn && act.RunID != "" {
				runs[act.RunID] = true
			}
		}
		for _, b := range a.blocks {
			if out := b.artifact; out != nil && out != c && runs[out.turn] && out.receipt.Kind != "pack result" {
				p.outputs = append(p.outputs, out)
			}
		}
		p.links = make([]widget.Clickable, len(p.outputs))
		p.rows = append(p.rows, fmt.Sprintf("%d recorded outputs for this run and direct children", len(p.outputs)))
	}
	a.evidence = p
	if c.receipt.Kind == "attempt" && a.rt.LocalArtifact(c.receipt) {
		a.refreshProjectAsync()
	}
}

func (a *App) attemptRows(p *evidencePanel) []string {
	r := p.card.receipt
	if r.Kind != "attempt" || !a.rt.LocalArtifact(r) {
		return p.rows
	}
	rows := p.rows
	if !a.projectLoaded && a.projectLoading {
		return append(rows, "Looking up recorded evidence…")
	}
	for _, e := range a.project.Graph.Evidence {
		if e.AttemptID != r.Reference || r.Decision != nil && r.Decision.Target != e.TaskID {
			continue
		}
		row := "Evidence " + inspectorText(e.ID)
		if e.CriterionID != "" {
			row += " · criterion " + inspectorText(e.CriterionID)
		}
		rows = append(rows, row)
		if len(rows)-len(p.rows) == 16 {
			return append(rows, "Showing up to 16 references.")
		}
	}
	if len(rows) == len(p.rows) {
		return append(rows, "No matching project evidence available.")
	}
	return rows
}

func (a *App) leaveEvidence() {
	a.evidence = nil
	if a.overlay == overlayInspector {
		a.requestFocus(focusOverlay)
	} else {
		a.requestFocus(focusComposer)
	}
}

func (a *App) canInvestigate(r runtime.Artifact) bool {
	return !a.busy && (r.Status == "failed" || r.Checks != nil && r.Checks.Failed > 0)
}
func (a *App) investigate(p *evidencePanel) {
	if a.evidence != p || a.cards[p.card.id] != p.card || !a.canInvestigate(p.card.receipt) {
		return
	}
	if a.editor.Text() != "" {
		a.announceWarning("Save or clear your draft before preparing an investigation.")
		return
	}
	prompt := "Investigate the recorded failure"
	if s := p.card.receipt.Checks; s != nil {
		prompt += fmt.Sprintf(" at check %d", s.FirstFailure)
	}
	prompt += ". Explain the cause and suggest the smallest fix. Do not change files."
	a.editor.SetText(prompt)
	a.editor.SetCaret(len(prompt), len(prompt))
	a.leaveEvidence()
	if a.overlay == overlayInspector {
		a.closeOverlay()
	}
}

func (a *App) layoutEvidence(gtx layout.Context, p *evidencePanel) layout.Dimensions {
	if p.back.Clicked(gtx) {
		a.leaveEvidence()
		return layout.Dimensions{}
	}
	r := p.card.receipt
	rows := a.attemptRows(p)
	if p.investigate.Clicked(gtx) {
		a.investigate(p)
	}
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 14, a.pal.Fg, displayIdentifier(r.Kind)+" · "+r.Status, font.Medium, 2)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &p.back, btnGhost, "Back", a.pal.Sidebar, a.pal.Fg)
					}))
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return material.List(a.th, &p.list).Layout(gtx, len(rows)+len(p.outputs), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Top: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if i < len(rows) {
							return a.label(gtx, 13, a.pal.Secondary, rows[i], font.Normal, 0)
						}
						j := i - len(rows)
						out, link := p.outputs[j], &p.links[j]
						if link.Clicked(gtx) {
							switch {
							case len(out.changes) > 0:
								a.openReview(out, 0, false)
							case out.receipt.Kind == "file":
								a.openPreview(out)
							default:
								a.openEvidence(out)
							}
						}
						return link.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return a.label(gtx, 13, a.pal.Accent, "› "+out.receipt.Kind+" · "+inspectorText(out.title)+" · "+out.receipt.Status, font.Medium, 0)
						})
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !a.canInvestigate(r) {
					return layout.Dimensions{}
				}
				return a.button(gtx, &p.investigate, btnSoft, "Draft investigation", a.pal.Sidebar, a.pal.Accent)
			}))
	})
}
