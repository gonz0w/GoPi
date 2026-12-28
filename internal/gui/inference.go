package gui

import (
	"encoding/json"
	"fmt"
	"forge/internal/event"
	"runtime/metrics"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Only numeric observations and display identifiers survive the event.
type requestReading struct {
	id, session, run, source          string
	revision                          uint64
	at                                time.Time
	tokens, budget                    int
	strategy, provider, model, status string
	first, rate, memory               string
}

type inferenceView struct {
	current            requestReading
	since              time.Time
	heap               string
	list               widget.List
	selectModel, close widget.Clickable
}

func (v *inferenceView) reset() {
	v.current = requestReading{}
	v.since = time.Now()
}

func (a *App) modelRevision() uint64 {
	if a.rt == nil || a.rt.Models == nil {
		return 0
	}
	return a.rt.Models.Revision()
}

type inferenceData struct {
	ID       string `json:"request_id"`
	Revision uint64 `json:"model_revision"`
	Tokens   *int   `json:"after_tokens"`
	Budget   int    `json:"budget"`
	Strategy string `json:"strategy"`
	Provider string `json:"provider"`
	Model    string `json:"provider_model"`
	Profile  string `json:"model_profile"`
	Status   string `json:"status"`
	Duration int64  `json:"duration_ms"`
	First    *int64 `json:"first_delta_us"`
	Reported bool   `json:"usage_reported"`
	Input    bool   `json:"input_observed"`
	Output   bool   `json:"output_observed"`
	Usage    struct {
		In    *int                       `json:"input_tokens"`
		Out   *int                       `json:"output_tokens"`
		Stats map[string]json.RawMessage `json:"provider_stats"`
	} `json:"provider_usage"`
}

func (a *App) observeInference(ev event.Event) {
	switch ev.Type {
	case event.ModelContextBudgeted, event.ModelReqStarted, event.ModelReqCompleted:
	default:
		return
	}
	v := &a.inference
	if a.SessionID() == "" || ev.SessionID == "" || ev.RunID == "" || !strings.HasPrefix(ev.Source, "model/") || ev.Timestamp.Before(v.since) || len(ev.Data) > 64<<10 {
		return
	}
	var d inferenceData
	if json.Unmarshal(ev.Data, &d) != nil || d.ID == "" {
		return
	}
	r := &v.current
	if ev.Type != event.ModelReqCompleted {
		if d.Revision != a.modelRevision() || ev.Timestamp.Before(r.at) {
			return
		}
	}
	same := r.id == d.ID && r.session == ev.SessionID && r.run == ev.RunID && r.source == ev.Source
	switch ev.Type {
	case event.ModelContextBudgeted, event.ModelReqStarted:
		if !same {
			*r = requestReading{id: d.ID, session: ev.SessionID, run: ev.RunID, source: ev.Source, revision: d.Revision, at: ev.Timestamp, status: "Preparing"}
		}
		if r.status != "Preparing" {
			return
		}
		if ev.Type == event.ModelContextBudgeted {
			if d.Budget > 0 && d.Tokens != nil && *d.Tokens >= 0 && (d.Strategy == "estimated" || d.Strategy == "exact") {
				r.budget, r.tokens, r.strategy = d.Budget, *d.Tokens, d.Strategy
			}
			return
		}
		r.model = inspectorText(d.Model)
		if r.model == "" {
			r.model = inspectorText(d.Profile)
		}
		r.provider = inspectorText(d.Provider)
		r.status = "Running"
	case event.ModelReqCompleted:
		if !same || r.status != "Running" || r.revision != a.modelRevision() {
			return
		}
		if d.Status != "ok" {
			r.status = "Incomplete"
			return
		}
		r.status = "Complete"
		if d.First != nil && *d.First >= 0 && *d.First/1000 <= d.Duration {
			r.first = fmt.Sprintf("%.1f ms", float64(*d.First)/1000)
		}
		if !d.Reported {
			return
		}
		if d.Input && d.Usage.In != nil && *d.Usage.In >= 0 {
			r.tokens, r.strategy = *d.Usage.In, "provider"
		}
		if d.Output && d.Usage.Out != nil && *d.Usage.Out >= 0 && d.Duration > 0 {
			r.rate = fmt.Sprintf("%.1f tokens/s", float64(*d.Usage.Out)*1000/float64(d.Duration))
		}
		var peak uint64
		if json.Unmarshal(d.Usage.Stats["peak_memory_bytes"], &peak) == nil && peak > 0 {
			r.memory = mib(peak)
		}
	}
}

func mib(n uint64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }
func (a *App) reading() requestReading {
	r := a.inference.current
	if r.id != "" && r.revision != a.modelRevision() {
		a.inference.reset()
		return requestReading{}
	}
	return r
}

func (a *App) inferenceCaption() string {
	r := a.reading()
	model := a.rt.ConnectionStatus().Model
	if model == "" {
		model = "Connect"
		if label, cmd := a.profileCaption(); cmd == "/model" {
			model = strings.TrimPrefix(label, "Profile · ")
		}
	}
	if r.budget > 0 {
		prefix := ""
		if r.strategy == "estimated" {
			prefix = "~"
		}
		return fmt.Sprintf("%s%.0f%% · %s", prefix, 100*float64(r.tokens)/float64(r.budget), inspectorText(model))
	}
	return inspectorText(model) + " · Info"
}

func (a *App) openInference() {
	v := &a.inference
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	v.heap = ""
	if s[0].Value.Kind() == metrics.KindUint64 {
		v.heap = mib(s[0].Value.Uint64())
	}
	v.list.Axis = layout.Vertical
	v.list.Position = layout.Position{}
	a.overlay = overlayInference
	a.overlayAt = time.Now()
	a.requestFocus(focusOverlay)
}

func (v *inferenceView) rows(r requestReading, profile string) []string {
	rows := []string{"Current · " + profile}
	if r.id == "" {
		rows = append(rows, "No request observed in this session.")
	} else {
		rows = append(rows, "Latest request · "+r.status+" · "+shortRunID(r.run))
		if r.model != "" {
			rows = append(rows, strings.TrimSpace(r.provider+" "+r.model))
		}
		if r.strategy != "" {
			count := fmt.Sprintf("%d", r.tokens)
			if r.budget > 0 {
				count += fmt.Sprintf(" / %d", r.budget)
			}
			rows = append(rows, "Input tokens · "+count+" · "+r.strategy)
		}
	}
	for _, f := range [][2]string{{"First token (text or reasoning)", r.first}, {"Output / total request time", r.rate}, {"Provider peak memory", r.memory}, {"Forge Go heap at open", v.heap}} {
		value := f[1]
		if value == "" {
			value = "Unknown"
		}
		rows = append(rows, f[0]+" · "+value)
	}
	return rows
}

func (a *App) layoutInference(gtx layout.Context) layout.Dimensions {
	v := &a.inference
	profile, command := a.profileCaption()
	rows := v.rows(a.reading(), profile)
	if v.close.Clicked(gtx) {
		a.closeOverlay()
		return layout.Dimensions{}
	}
	if v.selectModel.Clicked(gtx) && !a.busy {
		a.closeOverlay()
		a.command(command)
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 18, a.pal.Fg, "Inference", font.Medium, 1)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(a.th, &v.list).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return layout.Inset{Top: 9, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 14, a.pal.Secondary, rows[i], font.Normal, 0)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if a.busy {
						return layout.Dimensions{}
					}
					label := "Select model"
					if command == "/connect" {
						label = "Connect"
					}
					return a.button(gtx, &v.selectModel, btnSoft, label, a.pal.Card, a.pal.Accent)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &v.close, btnGhost, "Close", a.pal.Card, a.pal.Fg)
				}))
		}))
}
