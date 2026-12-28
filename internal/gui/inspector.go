package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
	"time"

	"forge/internal/event"
	uilayout "forge/internal/layout"
	"forge/internal/model"
	"forge/internal/planning"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

type inspectorTab uint8

const (
	inspectorActivity inspectorTab = iota
	inspectorProject
	inspectorDetails
)

type activityItem struct {
	ID          string
	RunID       string
	ParentRunID string
	RequestID   string
	CallID      string
	NodeID      string
	Actor       string
	Kind        string
	Title       string
	Text        string
	Raw         string
	Status      string
	Source      string
	Sequence    int64
	StartedAt   time.Time
	CompletedAt time.Time
	Duration    time.Duration
	Completed   bool
	Historical  bool
	Events      []activityEventDetail
}

type activityEventDetail struct {
	Type      string
	Status    string
	Text      string
	Raw       string
	Timestamp time.Time
}

type projectSnapshot struct {
	Report planning.StatusReport
	Phases []planning.Phase
	Tasks  []planning.Task
}

func hydrateActivities(messages []model.Message) []activityItem {
	var out []activityItem
	toolByID := map[string]int{}
	toolByName := map[string][]int{}
	turnID := ""
	for messageIndex, msg := range messages {
		if msg.Role == "user" {
			turnID = fmt.Sprintf("history:%d", messageIndex)
		}
		if msg.Role == "assistant" {
			for callIndex, call := range msg.ToolCalls {
				id := call.ID
				if id == "" {
					id = fmt.Sprintf("message:%d:tool:%d", messageIndex, callIndex)
				}
				item := activityItem{ID: "tool:" + id, RunID: turnID, CallID: call.ID, Kind: "tool", Title: call.Name, Status: "queued", Historical: true}
				if len(call.Arguments) > 0 {
					item.Raw = prettyEventData(call.Arguments)
				}
				item.Events = append(item.Events, activityEventDetail{Type: "tool.queued", Status: "queued", Raw: item.Raw})
				out = append(out, item)
				idx := len(out) - 1
				if call.ID != "" {
					toolByID[call.ID] = idx
				}
				toolByName[call.Name] = append(toolByName[call.Name], idx)
			}
			continue
		}
		if msg.Role != "tool" {
			continue
		}
		idx, ok := toolByID[msg.ToolCallID]
		if !ok && msg.Name != "" {
			for _, candidate := range toolByName[msg.Name] {
				if !out[candidate].Completed {
					idx, ok = candidate, true
					break
				}
			}
		}
		if !ok {
			id := msg.ToolCallID
			if id == "" {
				id = fmt.Sprintf("message:%d", messageIndex)
			}
			out = append(out, activityItem{ID: "tool:" + id, RunID: turnID, CallID: msg.ToolCallID, Kind: "tool", Title: msg.Name, Historical: true})
			idx = len(out) - 1
		}
		item := &out[idx]
		if item.Title == "" {
			item.Title = msg.Name
		}
		item.Text = strings.TrimSpace(msg.Content)
		item.Status = "complete"
		item.Completed = true
		item.Events = append(item.Events, activityEventDetail{Type: "tool.completed", Status: "complete", Text: item.Text})
	}
	return out
}

func (a *App) appendActivity(item activityItem) {
	if item.ID == "" {
		item.ID = fmt.Sprintf("activity:%d", len(a.activities))
	}
	a.activities = append(a.activities, item)
}

func (a *App) activityByCall(callID string) *activityItem {
	return a.activityByCallRun(callID, "")
}

func (a *App) activityByCallRun(callID, runID string) *activityItem {
	if callID == "" {
		return nil
	}
	for i := range a.activities {
		if a.activities[i].CallID == callID && (runID == "" || a.activities[i].RunID == runID) {
			return &a.activities[i]
		}
	}
	return nil
}

func (a *App) activityByID(id string) *activityItem {
	for i := range a.activities {
		if a.activities[i].ID == id {
			return &a.activities[i]
		}
	}
	return nil
}

func (a *App) activityByNodeRun(nodeID, runID string) *activityItem {
	if nodeID == "" {
		return nil
	}
	for i := len(a.activities) - 1; i >= 0; i-- {
		if a.activities[i].NodeID == nodeID && a.activities[i].RunID == runID {
			return &a.activities[i]
		}
	}
	return nil
}

func (a *App) upsertToolActivity(callID, name, nodeID, runID, parentRunID string, at time.Time) *activityItem {
	var item *activityItem
	if nodeID != "" {
		item = a.activityByNodeRun(nodeID, runID)
	}
	if item == nil {
		item = a.activityByCallRun(callID, runID)
	}
	if item != nil {
		if name != "" {
			if nodeID == "" || item.Title == "" {
				item.Title = name
			}
			item.Kind = "tool"
		}
		item.NodeID = nodeID
		item.CallID = callID
		if item.RunID == "" {
			item.RunID = runID
		}
		if item.ParentRunID == "" {
			item.ParentRunID = parentRunID
		}
		return item
	}
	id := "tool:" + runID + ":" + callID
	if callID == "" {
		id = fmt.Sprintf("tool:%s:%s:%d", runID, name, len(a.activities))
	}
	a.appendActivity(activityItem{ID: id, RunID: runID, ParentRunID: parentRunID, CallID: callID, NodeID: nodeID, Kind: "tool", Title: name, Status: "preparing", StartedAt: at})
	return &a.activities[len(a.activities)-1]
}

func isInspectableEventType(eventType string) bool {
	switch eventType {
	case event.AgentStarted, event.AgentCompleted,
		event.ModelReqStarted, event.ModelReqCompleted, event.ModelRetry, event.ModelContextBudgeted,
		event.RepositoryContextFrozen, event.GraphStarted, event.GraphNodeStarted, event.GraphNodeDone,
		event.GraphRoute, event.GraphCompleted, event.SandboxStarted, event.SandboxOutput,
		event.SandboxCompleted, event.StateUpdated, event.PolicyAllowed, event.ErrorEvent:
		return true
	default:
		return false
	}
}

func (a *App) recordActivityEvent(ev event.Event) {
	data := eventData(ev.Data)
	if strings.HasPrefix(ev.Type, "sandbox.") {
		if item := a.activityByCallRun(firstString(data, "call_id", "id"), ev.RunID); item != nil {
			item.Raw = prettyEventData(ev.Data)
			if text := activityText(ev.Type, data); hasVisibleContent(text) {
				item.Text = strings.TrimSpace(text)
			}
			appendActivityEvent(item, ev)
			return
		}
	}
	id := activityEventID(ev, data, len(a.activities))
	var item *activityItem
	if ev.Type == event.GraphNodeStarted || ev.Type == event.GraphNodeDone {
		item = a.activityByNodeRun(stringValue(data, "node"), ev.RunID)
		if ev.Type == event.GraphNodeStarted && item != nil && item.Completed {
			item = nil
			id += ":" + eventIdentitySuffix(ev, len(a.activities))
		}
	} else {
		item = a.activityByID(id)
	}
	if item == nil {
		a.appendActivity(activityItem{
			ID: id, RunID: ev.RunID, ParentRunID: ev.ParentRunID,
			RequestID: stringValue(data, "request_id"), NodeID: stringValue(data, "node"), Kind: activityKind(ev.Type),
			Title: activityTitle(ev.Type, data), Source: ev.Source, Sequence: ev.Sequence,
			StartedAt: ev.Timestamp,
		})
		item = &a.activities[len(a.activities)-1]
	}
	item.Raw = prettyEventData(ev.Data)
	if actor := firstString(data, "agent", "model"); actor != "" {
		item.Actor = actor
	}
	if text := activityText(ev.Type, data); hasVisibleContent(text) {
		item.Text = strings.TrimSpace(text)
	}
	item.Status = activityStatus(ev.Type, data)
	item.Duration = durationValue(data)
	if activityTerminal(ev.Type) {
		item.Completed = true
		item.CompletedAt = ev.Timestamp
		if item.Duration == 0 && !item.StartedAt.IsZero() {
			item.Duration = ev.Timestamp.Sub(item.StartedAt)
		}
	}
	item.Events = append(item.Events, activityEventDetail{
		Type: ev.Type, Status: item.Status, Text: activityText(ev.Type, data),
		Raw: prettyEventData(ev.Data), Timestamp: ev.Timestamp,
	})
}

func eventIdentitySuffix(ev event.Event, fallback int) string {
	if ev.ID != "" {
		return ev.ID
	}
	if ev.Sequence > 0 {
		return fmt.Sprint(ev.Sequence)
	}
	return fmt.Sprint(fallback)
}

func appendActivityEvent(item *activityItem, ev event.Event) {
	data := eventData(ev.Data)
	item.Events = append(item.Events, activityEventDetail{
		Type: ev.Type, Status: item.Status, Text: activityText(ev.Type, data),
		Raw: prettyEventData(ev.Data), Timestamp: ev.Timestamp,
	})
}

func activityEventID(ev event.Event, data map[string]any, fallback int) string {
	requestID := stringValue(data, "request_id")
	node := stringValue(data, "node")
	switch ev.Type {
	case event.AgentStarted, event.AgentCompleted:
		return "agent:" + ev.RunID
	case event.ModelReqStarted, event.ModelReqCompleted:
		return "model:" + ev.RunID + ":" + requestID
	case event.GraphStarted, event.GraphCompleted:
		return "graph:" + ev.RunID
	case event.GraphNodeStarted, event.GraphNodeDone:
		return "graph-node:" + ev.RunID + ":" + node
	case event.SandboxStarted, event.SandboxOutput, event.SandboxCompleted:
		return "sandbox:" + ev.RunID + ":" + firstString(data, "sandbox_id", "call_id", "tool")
	}
	if ev.ID != "" {
		return "event:" + ev.ID
	}
	return fmt.Sprintf("event:%s:%s:%d", ev.RunID, ev.Type, fallback)
}

func activityKind(eventType string) string {
	if before, _, ok := strings.Cut(eventType, "."); ok {
		return before
	}
	return eventType
}

func activityTitle(eventType string, data map[string]any) string {
	switch eventType {
	case event.AgentStarted, event.AgentCompleted:
		if actor := stringValue(data, "agent"); actor != "" {
			return actor
		}
		return "Agent"
	case event.ModelReqStarted, event.ModelReqCompleted:
		if turn := integerValue(data, "turn"); turn > 0 {
			return fmt.Sprintf("Model turn %d", turn)
		}
		return "Model request"
	case event.ModelRetry:
		return "Model retry"
	case event.RepositoryContextFrozen:
		return "Repository context"
	case event.StateUpdated:
		return "State update"
	case event.PolicyAllowed:
		return "Policy check"
	}
	if value := firstString(data, "node", "graph", "tool", "agent", "name"); value != "" {
		return value
	}
	return strings.ReplaceAll(eventType, ".", " ")
}

func activityText(eventType string, data map[string]any) string {
	if eventType == event.GraphRoute {
		return firstString(data, "from") + " -> " + firstString(data, "to")
	}
	if eventType == event.SandboxOutput {
		parts := make([]string, 0, 2)
		if stdout := stringValue(data, "stdout"); hasVisibleContent(stdout) {
			parts = append(parts, stdout)
		}
		if stderr := stringValue(data, "stderr"); hasVisibleContent(stderr) {
			parts = append(parts, "stderr:\n"+stderr)
		}
		return strings.Join(parts, "\n")
	}
	return firstString(data, "error", "reason", "output", "message", "result")
}

func activityStatus(eventType string, data map[string]any) string {
	if status := stringValue(data, "status"); status != "" {
		return status
	}
	switch eventType {
	case event.AgentCompleted, event.ModelReqCompleted, event.GraphNodeDone, event.GraphCompleted, event.SandboxCompleted:
		return "complete"
	case event.ErrorEvent:
		return "failed"
	case event.PolicyAllowed:
		return "allowed"
	case event.ModelRetry:
		return "retrying"
	default:
		return "running"
	}
}

func activityTerminal(eventType string) bool {
	switch eventType {
	case event.AgentCompleted, event.ModelReqCompleted, event.GraphNodeDone, event.GraphCompleted, event.SandboxCompleted, event.ErrorEvent, event.PolicyAllowed:
		return true
	default:
		return false
	}
}

func prettyEventData(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "Malformed event payload: " + err.Error()
	}
	formatted, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(formatted)
}

func (a *App) openInspector(tab inspectorTab) {
	a.releasePreview()
	a.inspectorTab = tab
	if tab == inspectorProject && !a.projectLoaded {
		a.refreshProjectAsync()
	}
	if !a.docked("inspector") || a.panels.HideInspector {
		a.showInspectorOverlay()
	}
}

func (a *App) showInspectorOverlay() {
	a.overlay = overlayInspector
	a.overlayAt = time.Now()
	a.requestFocus(focusOverlay)
}

func (a *App) openInspectorForRun(runID string) {
	delete(a.collapsedRuns, runID)
	a.inspectorPick = ""
	a.inspectorRun = runID
	a.inspectorTab = inspectorActivity
	rows := a.activityRows()
	for i, row := range rows {
		if row.runID == runID {
			a.inspectorList.Position.First = i
			a.inspectorList.Position.Offset = 0
			break
		}
	}
	a.openInspector(inspectorActivity)
}

func (a *App) conversationBlockIndices() []int {
	indices := make([]int, 0, len(a.blocks))
	for i := range a.blocks {
		if !isConversationBlock(a.blocks[i]) || !hasVisibleContent(a.blocks[i].Text) {
			continue
		}
		indices = append(indices, i)
	}
	return indices
}

func (a *App) layoutTurnActivityLink(gtx layout.Context, bl *block) layout.Dimensions {
	count, tools, status, duration := a.turnActivitySummary(bl.RunID)
	if count == 0 {
		return layout.Dimensions{}
	}
	click := a.blockControl(a.turnActivity, bl.ID)
	if click.Clicked(gtx) {
		a.openInspectorForRun(bl.RunID)
	}
	parts := []string{fmt.Sprintf("Activity · %d steps", count)}
	if count == 1 {
		parts[0] = "Activity · 1 step"
	}
	if tools > 0 {
		if tools == 1 {
			parts = append(parts, "1 tool")
		} else {
			parts = append(parts, fmt.Sprintf("%d tools", tools))
		}
	}
	if duration > 0 {
		parts = append(parts, duration.Round(time.Millisecond).String())
	}
	if status != "" {
		parts = append(parts, status)
	}
	return layout.Inset{Top: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, activityStatusColor(a, status), strings.Join(parts, " · ")+"  >", font.Medium, 1)
			})
		})
	})
}

func (a *App) turnActivitySummary(runID string) (count, tools int, status string, duration time.Duration) {
	count, status, duration = a.runSummary(runID)
	for i := range a.activities {
		if a.activities[i].RunID == runID && a.activities[i].Kind == "tool" {
			tools++
		}
	}
	return
}

func layoutHasNode(node uilayout.Node, kind string) bool {
	if strings.EqualFold(node.Type, kind) {
		return true
	}
	for _, child := range node.Children {
		if layoutHasNode(child, kind) {
			return true
		}
	}
	return false
}

func (a *App) layoutInspectorSurface(gtx layout.Context) layout.Dimensions {
	a.fill(gtx, a.pal.Sidebar)
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(a.vLine),
		layout.Flexed(1, a.layoutInspectorPanel),
	)
}

func (a *App) layoutInspectorPanel(gtx layout.Context) layout.Dimensions {
	if a.preview != nil {
		return a.layoutPreview(gtx, a.preview)
	}
	for i := 0; i < 2; i++ {
		if a.inspectorTabs[i].Clicked(gtx) {
			a.inspectorTab = inspectorTab(i)
			a.inspectorList.Position.First = 0
			a.inspectorList.Position.Offset = 0
			if a.inspectorTab == inspectorProject && !a.projectLoaded {
				a.refreshProjectAsync()
			}
		}
	}
	st := a.rt.ConnectionStatus()
	modelName := st.Model
	if modelName == "" {
		modelName = "no model"
	}
	connection := modelName + " · " + a.agent
	if st.Provider != "" {
		connection = st.Provider + " / " + connection
	}
	return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(10), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 11, a.pal.Muted, "INSPECTOR", font.Medium, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 10, a.pal.Muted, connection, font.Normal, 1)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				labels := []string{"Activity", "Project"}
				children := make([]layout.FlexChild, 0, len(labels)*2)
				for i, label := range labels {
					i, label := i, label
					if i > 0 {
						children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(5)}.Layout))
					}
					children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						variant := btnGhost
						tint := a.pal.Muted
						activeTab := int(a.inspectorTab)
						if a.inspectorTab == inspectorDetails {
							activeTab = int(inspectorActivity)
						}
						if activeTab == i {
							variant, tint = btnSoft, a.pal.Accent
						}
						return a.button(gtx, &a.inspectorTabs[i], variant, label, a.pal.Sidebar, tint)
					}))
				}
				return layout.Flex{}.Layout(gtx, children...)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(a.hLine),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch a.inspectorTab {
				case inspectorProject:
					return a.layoutProjectInspector(gtx)
				case inspectorDetails:
					return a.layoutDetailsInspector(gtx)
				default:
					return a.layoutActivityInspector(gtx)
				}
			}),
		)
	})
}

type activityRow struct {
	header bool
	runID  string
	depth  int
	item   *activityItem
}

func (a *App) activityRows() []activityRow {
	type group struct {
		runID, parent string
		items         []*activityItem
	}
	var groups []group
	byRun := map[string]int{}
	for i := range a.activities {
		item := &a.activities[i]
		runID := item.RunID
		if runID == "" {
			runID = "local"
		}
		idx, ok := byRun[runID]
		if !ok {
			idx = len(groups)
			byRun[runID] = idx
			groups = append(groups, group{runID: runID, parent: item.ParentRunID})
		}
		groups[idx].items = append(groups[idx].items, item)
	}
	depthOf := func(runID string) int {
		depth := 0
		seen := map[string]bool{}
		for {
			idx, ok := byRun[runID]
			if !ok || groups[idx].parent == "" || seen[runID] {
				return depth
			}
			seen[runID] = true
			runID = groups[idx].parent
			depth++
		}
	}
	var rows []activityRow
	for i := range groups {
		g := &groups[i]
		depth := depthOf(g.runID)
		rows = append(rows, activityRow{header: true, runID: g.runID, depth: depth})
		if a.runCollapsed(g.runID) {
			continue
		}
		for _, item := range g.items {
			rows = append(rows, activityRow{runID: g.runID, depth: depth + 1, item: item})
		}
	}
	return rows
}

func (a *App) runCollapsed(runID string) bool {
	return a.collapsedRuns[runID]
}

func (a *App) layoutActivityInspector(gtx layout.Context) layout.Dimensions {
	rows := a.activityRows()
	if len(rows) == 0 {
		return a.inspectorEmpty(gtx, "No operational activity yet. Tool calls, lifecycle work, and execution details will appear here.")
	}
	return materialList(a, gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		row := rows[i]
		if row.header {
			return a.layoutRunRow(gtx, row)
		}
		return a.layoutActivityItemRow(gtx, row)
	})
}

// Gio's material.List call is kept behind a tiny helper so all inspector tabs
// share the same scroll state without duplicating list setup.
func materialList(a *App, gtx layout.Context, count int, row func(layout.Context, int) layout.Dimensions) layout.Dimensions {
	return material.List(a.th, &a.inspectorList).Layout(gtx, count, row)
}

func (a *App) layoutRunRow(gtx layout.Context, row activityRow) layout.Dimensions {
	click := a.blockControl(a.runToggle, row.runID)
	if click.Clicked(gtx) {
		a.collapsedRuns[row.runID] = !a.collapsedRuns[row.runID]
	}
	count, status, duration := a.runSummary(row.runID)
	mark := "v"
	if a.runCollapsed(row.runID) {
		mark = ">"
	}
	label := a.runLabel(row.runID)
	meta := fmt.Sprintf("%d steps · %s", count, status)
	if duration > 0 {
		meta += " · " + duration.Round(time.Millisecond).String()
	}
	return layout.Inset{Left: unit.Dp(float32(row.depth * 10)), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(7), Right: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 11, a.pal.Accent, mark, font.Medium, 1)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(7)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 11, a.pal.Fg, label, font.Medium, 1) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 9, a.statusColor(status), meta, font.Normal, 1)
					}),
				)
			})
		})
	})
}

func (a *App) layoutActivityItemRow(gtx layout.Context, row activityRow) layout.Dimensions {
	item := row.item
	visual := a.visualFor(item.Kind)
	click := a.blockControl(a.activityClick, item.ID)
	if click.Clicked(gtx) {
		a.inspectorPick = item.ID
		a.inspectorTab = inspectorDetails
		a.activityReturnFirst = a.inspectorList.Position.First
		a.activityReturnOffset = a.inspectorList.Position.Offset
		a.inspectorList.Position.First = 0
		a.inspectorList.Position.Offset = 0
	}
	return layout.Inset{Left: unit.Dp(float32(row.depth * 10)), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(9), Right: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 12, visual.FG, displayIdentifier(item.Title), font.Medium, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 10, a.statusColor(item.Status), displayIdentifier(item.Status), font.Normal, 1)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						meta := activityMeta(item)
						return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 10, a.pal.Muted, meta, font.Normal, 1) })
					}),
				)
			})
			call := macro.Stop()
			bg := visual.BG
			if click.Hovered() {
				bg = mix(bg, a.pal.Fg, 0.08)
			}
			radius := a.theme.Semantic.Radii.Small
			if radius <= 0 {
				radius = 7
			}
			a.paintSurface(gtx, dims.Size, bg, visual.Border, unit.Dp(radius))
			stripeWidth := gtx.Dp(3)
			paint.FillShape(gtx.Ops, visual.Accent, clip.Rect{Max: image.Pt(stripeWidth, dims.Size.Y)}.Op())
			call.Add(gtx.Ops)
			return dims
		})
	})
}

func activityStatusColor(a *App, status string) color.NRGBA {
	return a.statusColor(status)
}

func (a *App) runSummary(runID string) (count int, status string, duration time.Duration) {
	status = "complete"
	var first, last time.Time
	for i := range a.activities {
		item := &a.activities[i]
		itemRun := item.RunID
		if itemRun == "" {
			itemRun = "local"
		}
		if itemRun != runID {
			continue
		}
		count++
		if item.Status == "failed" || item.Status == "denied" || item.Status == "blocked" {
			status = item.Status
		} else if !item.Completed && status == "complete" {
			status = item.Status
		}
		if first.IsZero() || !item.StartedAt.IsZero() && item.StartedAt.Before(first) {
			first = item.StartedAt
		}
		end := item.CompletedAt
		if end.IsZero() {
			end = item.StartedAt.Add(item.Duration)
		}
		if end.After(last) {
			last = end
		}
	}
	if !first.IsZero() && last.After(first) {
		duration = last.Sub(first)
	}
	return
}

func shortRunID(runID string) string {
	if strings.HasPrefix(runID, "history:") {
		return "Historical turn"
	}
	if runID == "local" || runID == "" {
		return "Local activity"
	}
	if len(runID) > 12 {
		return "Turn · Run " + runID[:8]
	}
	return "Turn · Run " + runID
}

func (a *App) runLabel(runID string) string {
	if strings.HasPrefix(runID, "history:") || runID == "local" || runID == "" {
		return shortRunID(runID)
	}
	for i := range a.activities {
		item := &a.activities[i]
		if item.RunID != runID {
			continue
		}
		if item.Kind == "graph" && item.Title != "" {
			return "Workflow · " + displayIdentifier(item.Title)
		}
		if item.Kind == "agent" && item.Actor != "" {
			return "Agent · " + displayIdentifier(item.Actor)
		}
	}
	return shortRunID(runID)
}

func activityMeta(item *activityItem) string {
	parts := []string{displayIdentifier(item.Kind)}
	if item.Actor != "" {
		parts = append(parts, displayIdentifier(item.Actor))
	}
	if source := strings.TrimPrefix(item.Source, "tool/"); source != "" && source != item.Source {
		parts = append(parts, source)
	}
	if item.Duration > 0 {
		parts = append(parts, item.Duration.Round(time.Millisecond).String())
	}
	return strings.Join(parts, " · ")
}

func (a *App) layoutDetailsInspector(gtx layout.Context) layout.Dimensions {
	item := a.activityByID(a.inspectorPick)
	if item == nil {
		return a.inspectorEmpty(gtx, "Select an activity to inspect its output, timing, identifiers, and normalized event data.")
	}
	copyText := item.Text
	if copyText == "" {
		copyText = item.Raw
	}
	dataJSON := normalizedDetailJSON(item)
	if a.detailsCopy.Clicked(gtx) {
		a.copyText(copyText)
	}
	if a.detailsDataCopy.Clicked(gtx) {
		a.copyText(dataJSON)
	}
	if a.detailsBack.Clicked(gtx) {
		a.inspectorTab = inspectorActivity
		a.inspectorList.Position.First = a.activityReturnFirst
		a.inspectorList.Position.Offset = a.activityReturnOffset
		return a.layoutActivityInspector(gtx)
	}
	visual := a.visualFor(item.Kind)
	return materialList(a, gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		durationText := ""
		if item.Duration > 0 {
			durationText = item.Duration.Round(time.Millisecond).String()
		}
		rows := [][2]string{
			{"status", item.Status}, {"kind", displayIdentifier(item.Kind)}, {"duration", durationText}, {"run", item.RunID}, {"parent", item.ParentRunID},
			{"actor", displayIdentifier(item.Actor)}, {"node", item.NodeID},
			{"request", item.RequestID}, {"call", item.CallID}, {"source", item.Source},
		}
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &a.detailsBack, btnGhost, "<  Back to activity", a.pal.Sidebar, visual.Accent)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 15, visual.FG, displayIdentifier(item.Title), font.Medium, 2)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if copyText == "" {
							return layout.Dimensions{}
						}
						return a.button(gtx, &a.detailsCopy, btnGhost, "Copy", a.pal.Sidebar, a.pal.Muted)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		}
		for _, row := range rows {
			if row[1] == "" {
				continue
			}
			row := row
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return a.label(gtx, 10, a.pal.Muted, row[0]+"  ", font.Normal, 1)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							valueColor := a.pal.Fg
							if row[0] == "status" {
								valueColor = a.statusColor(row[1])
							}
							return a.label(gtx, 10, valueColor, row[1], font.Medium, 2)
						}),
					)
				})
			}))
		}
		body := strings.TrimSpace(item.Text)
		if item.Historical && !item.Completed && body == "" {
			body = "Output was not retained for this historical activity."
		}
		if hasVisibleContent(body) {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, visual.Accent, "OUTPUT", font.Medium, 1)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(5)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if _, ok := formattedJSON(body); ok {
						return a.layoutJSON(gtx, body)
					}
					return a.plainTranscriptText(gtx, "details:"+item.ID, body, a.pal.Fg, false)
				}),
			)
		}
		if len(item.Events) > 0 {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, visual.Accent, "TIMELINE", font.Medium, 1)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(5)}.Layout),
			)
			for _, detail := range item.Events {
				detail := detail
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					when := "historical"
					if !detail.Timestamp.IsZero() {
						when = detail.Timestamp.Local().Format("15:04:05.000")
					}
					label := when + " · " + detail.Type
					if detail.Status != "" {
						label += " · " + detail.Status
					}
					return layout.Inset{Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 10, activityStatusColor(a, detail.Status), label, font.Normal, 2)
					})
				}))
			}
		}
		if hasVisibleContent(dataJSON) {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return a.label(gtx, 10, visual.Accent, "STRUCTURED DATA", font.Medium, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return a.button(gtx, &a.detailsDataCopy, btnGhost, "Copy JSON", a.pal.Sidebar, a.pal.Muted)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(5)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.layoutJSON(gtx, dataJSON)
				}),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (a *App) refreshProjectAsync() {
	if a.projectLoading || a.rt == nil {
		return
	}
	a.projectLoading = true
	a.projectErr = ""
	a.worker(func(ctx context.Context) {
		service, err := a.rt.PlanningService(ctx)
		var snapshot projectSnapshot
		if err == nil {
			snapshot.Report, err = service.Status(ctx)
		}
		if err == nil && snapshot.Report.ActiveMilestone != nil {
			snapshot.Phases, err = service.ListPhases(ctx, snapshot.Report.ActiveMilestone.ID)
		}
		if err == nil {
			for _, phase := range snapshot.Phases {
				tasks, taskErr := service.ListTasks(ctx, phase.ID)
				if taskErr != nil {
					err = taskErr
					break
				}
				snapshot.Tasks = append(snapshot.Tasks, tasks...)
			}
		}
		a.post(func() {
			a.projectLoading = false
			a.projectLoaded = err == nil
			a.project = snapshot
			if err != nil {
				a.projectErr = err.Error()
			}
		})
	})
}

func (a *App) layoutProjectInspector(gtx layout.Context) layout.Dimensions {
	launch := a.launchItems()
	a.ensureClicks(&a.launchClk, len(launch))
	for i := range launch {
		if a.launchClk[i].Clicked(gtx) {
			a.command(launch[i].Slash)
		}
	}
	if a.projectReload.Clicked(gtx) {
		a.projectLoaded = false
		a.refreshProjectAsync()
	}
	if !a.projectLoaded && !a.projectLoading && a.projectErr == "" {
		a.refreshProjectAsync()
	}
	if a.projectLoading {
		return a.inspectorEmpty(gtx, "Loading project lifecycle...")
	}
	if a.projectErr != "" {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.pal.Danger, a.projectErr, font.Normal, 4)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.button(gtx, &a.projectReload, btnSoft, "Retry", a.pal.Sidebar, a.pal.Accent)
			}),
		)
	}
	report := a.project.Report
	return materialList(a, gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		var children []layout.FlexChild
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 13, a.pal.Fg, "Project lifecycle", font.Medium, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &a.projectReload, btnGhost, "Refresh", a.pal.Sidebar, a.pal.Muted)
				}),
			)
		}))
		if report.Project == nil {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 12, a.pal.Muted, "No project has been initialized.", font.Normal, 3)
				})
			}))
		} else {
			children = append(children, inspectorSection(a, "PROJECT", report.Project.Name, string(report.Project.Status)))
		}
		if report.ActiveMilestone != nil {
			children = append(children, inspectorSection(a, "MILESTONE", report.ActiveMilestone.Title, string(report.ActiveMilestone.Status)))
		}
		next := strings.ReplaceAll(string(report.NextAction.Kind), "_", " ")
		if next != "" {
			children = append(children, inspectorSection(a, "NEXT ACTION", next, firstString(map[string]any{"task": report.NextAction.TaskID, "phase": report.NextAction.PhaseID, "milestone": report.NextAction.MilestoneID}, "task", "phase", "milestone")))
		}
		if len(a.project.Phases) > 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, a.pal.Muted, "PHASES", font.Medium, 1)
				})
			}))
			for _, phase := range a.project.Phases {
				phase := phase
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.projectEntityRow(gtx, phase.Title, string(phase.Status))
				}))
			}
		}
		if len(a.project.Tasks) > 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, a.pal.Muted, "TASKS", font.Medium, 1)
				})
			}))
			for _, task := range a.project.Tasks {
				task := task
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.projectEntityRow(gtx, task.Title, string(task.Status))
				}))
			}
		}
		children = append(children, a.projectSummaryChildren(report.Summary)...)
		if len(launch) > 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, a.pal.Muted, "COMMANDS", font.Medium, 1)
				})
			}))
			for i, item := range launch {
				i, item := i, item
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					label := item.Slash
					if item.Hint != "" {
						label += "  " + item.Hint
					}
					return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return a.button(gtx, &a.launchClk[i], btnSoft, label, a.pal.Sidebar, a.pal.Accent)
					})
				}))
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func inspectorSection(a *App, eyebrow, title, status string) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(13)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 10, a.pal.Muted, eyebrow, font.Medium, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 12, a.pal.Fg, title, font.Medium, 2) }),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 10, activityStatusColor(a, status), status, font.Normal, 1)
							}),
						)
					})
				}),
			)
		})
	})
}

func (a *App) projectEntityRow(gtx layout.Context, title, status string) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(5), Left: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 11, a.pal.Fg, title, font.Normal, 2) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 9, activityStatusColor(a, status), status, font.Normal, 1)
			}),
		)
	})
}

func (a *App) projectSummaryChildren(summary planning.Summary) []layout.FlexChild {
	type count struct {
		label string
		value int
	}
	var counts []count
	appendCounts := func(prefix string, values map[string]int) {
		keys := make([]string, 0, len(values))
		for key, value := range values {
			if value > 0 {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			counts = append(counts, count{prefix + " " + strings.ReplaceAll(key, "_", " "), values[key]})
		}
	}
	tasks := map[string]int{}
	for key, value := range summary.Tasks {
		tasks[string(key)] = value
	}
	appendCounts("tasks", tasks)
	if len(counts) == 0 {
		return nil
	}
	children := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 10, a.pal.Muted, "SUMMARY", font.Medium, 1)
		})
	})}
	for _, item := range counts {
		item := item
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 10, a.pal.Muted, item.label, font.Normal, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 10, a.pal.Fg, fmt.Sprint(item.value), font.Medium, 1)
					}),
				)
			})
		}))
	}
	return children
}

func (a *App) inspectorEmpty(gtx layout.Context, text string) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(12), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return a.label(gtx, 12, a.pal.Muted, text, font.Normal, 5)
	})
}
