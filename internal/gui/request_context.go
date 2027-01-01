package gui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"forge/internal/event"
)

type requestContext struct {
	Summary    *event.ContextSummary `json:"context_summary"`
	Tokens     *int                  `json:"after_tokens"`
	Budget     int                   `json:"budget"`
	Strategy   string                `json:"strategy"`
	Compacted  bool                  `json:"compacted"`
	Categories struct {
		Instructions int `json:"instructions"`
		Repository   int `json:"repository"`
		Conversation int `json:"conversation"`
		Tools        int `json:"tools"`
	} `json:"after_categories"`
}

func (r *requestContext) describe(status string) string {
	if r == nil || r.Summary == nil {
		return "Context breakdown unavailable for this request."
	}
	s := r.Summary
	label := "Prepared"
	if status == "ok" {
		label = "Sent"
	}
	rows := []string{label + " · input count unavailable"}
	if r.Tokens != nil && *r.Tokens >= 0 && (r.Strategy == "provider" || r.Strategy == "exact" || r.Strategy == "estimated") {
		count := fmt.Sprint(*r.Tokens)
		if r.Budget > 0 {
			count += fmt.Sprintf(" / %d", r.Budget)
		}
		rows[0] = fmt.Sprintf("%s · %s input tokens (%s)", label, count, r.Strategy)
	}
	c := r.Categories
	rows = append(rows, fmt.Sprintf("Instructions · ~%d tokens including skills", c.Instructions),
		fmt.Sprintf("Skills · bodies %d, menu entries %d", s.SkillBodies, s.SkillMenu),
		fmt.Sprintf("Conversation · messages %d, ~%d tokens", s.Messages, c.Conversation),
		fmt.Sprintf("Tool schemas · %d, ~%d tokens", s.Tools, c.Tools),
		fmt.Sprintf("Repository · ~%d tokens", c.Repository))
	if v := s.Repository; v != nil {
		if v.Graph {
			stage := "Graph"
			if v.Trimmed {
				stage = "Graph before final fit"
			}
			rows = append(rows, fmt.Sprintf("%s · seeds %d, relationships %d", stage, v.Seeds, v.Relationships))
			rows = append(rows, fmt.Sprintf("Seeds · symbols %d, lifecycle %d", v.SymbolSeeds, v.LifecycleSeeds))
		} else {
			rows = append(rows, fmt.Sprintf("Role context · symbol cards %d, lifecycle records %d", v.Symbols, v.Lifecycle))
		}
		if v.Trimmed {
			rows = append(rows, "Truncated · repository budget reached")
		}
	} else if c.Repository > 0 {
		rows = append(rows, "Repository sources unavailable")
	}
	if s.Files+s.Symbols+s.Tasks+s.Artifacts > 0 {
		rows = append(rows, fmt.Sprintf("Attachments · files %d, symbol excerpts %d, tasks %d, artifacts %d", s.Files, s.Symbols, s.Tasks, s.Artifacts))
	}
	if s.Excerpts > 0 {
		rows = append(rows, fmt.Sprintf("Selected excerpts · %d", s.Excerpts))
	}
	rows = append(rows, fmt.Sprintf("Excluded · session messages %d", s.Excluded))
	if r.Compacted {
		rows = append(rows, "Truncated · history compacted to fit the input budget")
	}
	return strings.Join(rows, "\n")
}

// Project only counts and operational identifiers into the request view.
// Do not retain opaque event JSON, provider errors, or input text.
func (a *App) recordRequestActivity(ev event.Event) bool {
	switch ev.Type {
	case event.ModelContextBudgeted, event.ModelReqStarted, event.ModelRetry, event.ModelReqCompleted:
	default:
		return false
	}
	if !strings.HasPrefix(ev.Source, "model/") {
		return false
	}
	session := a.SessionID()
	if session == "" || ev.SessionID == "" || ev.RunID == "" || (ev.SessionID != session && ev.ConversationSessionID != session) || len(ev.Data) > 1<<20 {
		return true
	}
	var data struct {
		ID       string `json:"request_id"`
		Turn     int    `json:"turn"`
		Agent    string `json:"agent"`
		Node     string `json:"node"`
		Status   string `json:"status"`
		Duration int64  `json:"duration_ms"`
	}
	if json.Unmarshal(ev.Data, &data) != nil || data.ID == "" {
		return true
	}
	safe := func(s string) string { return inspectorText(event.SanitizeProse(s)) }
	id := fmt.Sprintf("model:%q:%q:%q", ev.SessionID, ev.RunID, data.ID)
	item := a.activityByID(id)
	if item == nil {
		a.appendActivity(activityItem{ID: id, RunID: safe(ev.RunID), ParentRunID: safe(ev.ParentRunID), RequestID: safe(data.ID), Kind: "model", Source: safe(ev.Source), Title: "Model request", Sequence: ev.Sequence, StartedAt: ev.Timestamp, Status: "running", contextInfo: &requestContext{}})
		item = &a.activities[len(a.activities)-1]
	}
	if item.Completed {
		return true
	}
	switch ev.Type {
	case event.ModelContextBudgeted:
		var summary requestContext
		if json.Unmarshal(ev.Data, &summary) == nil {
			if summary.Strategy != "exact" && summary.Strategy != "estimated" {
				summary.Strategy = ""
			}
			item.contextInfo = &summary
		}
	case event.ModelReqStarted:
		item.Actor = safe(data.Agent)
		item.NodeID = safe(data.Node)
		if data.Turn > 0 {
			item.Title = fmt.Sprintf("Model turn %d", data.Turn)
		}
	case event.ModelRetry:
		item.Status = "retrying"
	case event.ModelReqCompleted:
		item.Completed = true
		item.CompletedAt = ev.Timestamp
		item.Status = "error"
		if data.Status == "ok" {
			item.Status = "ok"
			var usage inferenceData
			if json.Unmarshal(ev.Data, &usage) == nil && usage.Reported && usage.Input && usage.Usage.In != nil && *usage.Usage.In >= 0 {
				item.contextInfo.Tokens = usage.Usage.In
				item.contextInfo.Strategy = "provider"
			}
		}
		item.Duration = time.Duration(data.Duration) * time.Millisecond
	}
	item.Text = item.contextInfo.describe(item.Status)
	if item.contextInfo != nil && item.contextInfo.Summary != nil {
		raw, _ := json.Marshal(item.contextInfo)
		item.Raw = string(raw)
	}
	item.Events = append(item.Events, activityEventDetail{Type: ev.Type, Status: item.Status, Timestamp: ev.Timestamp})
	return true
}
