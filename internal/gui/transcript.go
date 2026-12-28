package gui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"forge/internal/event"
	uilayout "forge/internal/layout"
	"forge/internal/model"
)

type block struct {
	artifact    *artifactCard
	ID          string
	RunID       string
	CallID      string
	Kind        string
	Role        string
	Title       string
	Text        string
	Status      string
	Completed   bool
	Collapsed   bool
	CollapseSet bool
	StartedAt   time.Time
	CompletedAt time.Time
	Duration    time.Duration
	AppearedAt  time.Time
	ChangedAt   time.Time
}

func hydrateTranscript(messages []model.Message, options uilayout.ConversationOptions) []block {
	var out []block
	turnID := ""
	for messageIndex, msg := range messages {
		switch msg.Role {
		case "user", "assistant":
			if msg.Role == "user" {
				turnID = fmt.Sprintf("history:%d", messageIndex)
			}
			if msg.Role == "assistant" && hasVisibleContent(msg.Reasoning) {
				section := block{ID: fmt.Sprintf("message:%d:thinking", messageIndex), RunID: turnID, Kind: "thinking", Role: msg.Role, Text: msg.Reasoning, Status: "complete", Completed: true}
				applyCollapseDefault(&section, options)
				out = append(out, section)
			}
			if hasVisibleContent(msg.Content) {
				kind := msg.Role
				section := block{ID: fmt.Sprintf("message:%d:%s", messageIndex, kind), RunID: turnID, Kind: kind, Role: msg.Role, Text: msg.Content, Status: "complete", Completed: true}
				applyCollapseDefault(&section, options)
				out = append(out, section)
			}
		}
	}
	return out
}

func (a *App) addLegacy(kind, text string) {
	if len(a.blocks) == 0 {
		a.legacyToolID = ""
		a.chatList.Position.BeforeEnd = false
		a.chatList.ScrollToEnd = true
		a.newOutput = false
	}
	if kind == "tool" {
		// Hydration declares all calls before replaying their results. Prefer an
		// undeclared session call, then the oldest unfinished call of this name.
		if a.sess != nil {
			for _, msg := range a.sess.Messages {
				for _, call := range msg.ToolCalls {
					if call.Name == text && a.activityByCall(call.ID) == nil {
						a.appendActivity(activityItem{ID: "tool:" + call.ID, CallID: call.ID, Kind: "tool", Title: call.Name, Status: "queued", Historical: true})
						return
					}
				}
			}
		}
		for i := range a.activities {
			if a.activities[i].Kind == "tool" && a.activities[i].Title == text && !a.activities[i].Completed {
				a.legacyToolID = a.activities[i].ID
				return
			}
		}
	}
	if kind == "out" {
		for i := range a.activities {
			if a.activities[i].Kind == "tool" && !a.activities[i].Completed && (a.legacyToolID == "" || a.activities[i].ID == a.legacyToolID) {
				a.activities[i].Text = strings.TrimSpace(text)
				a.activities[i].Status = "complete"
				a.activities[i].Completed = true
				a.legacyToolID = ""
				return
			}
		}
	}
	section := block{ID: fmt.Sprintf("local:%d", len(a.blocks)), Kind: kind, Role: kind, Text: text, Status: "complete", Completed: true}
	applyCollapseDefault(&section, a.lay.Conversation)
	a.appendBlock(section)
}

func (a *App) applyTranscriptEvent(ev event.Event) bool {
	if strings.HasPrefix(ev.Type, "tool.") || strings.HasPrefix(ev.Type, "policy.") || ev.Type == event.ModelToolCall {
		ev = event.Sanitize(ev)
	}
	data := eventData(ev.Data)
	requestID := stringValue(data, "request_id")
	switch ev.Type {
	case event.ModelTextDelta:
		a.appendStream("assistant", ev.RunID, requestID, stringValue(data, "text"), ev.Timestamp)
		a.status = "writing"
	case event.ModelReasonDelta:
		a.appendStream("thinking", ev.RunID, requestID, stringValue(data, "text"), ev.Timestamp)
		a.status = "thinking"
	case event.ModelCompleted:
		a.completeModel(ev.RunID, requestID, stringValue(data, "text"), ev.Timestamp)
	case event.AgentTurnCompleted:
		a.completeAgentTurn(ev, data)
	case event.WorkflowStarted:
		a.addWorkflowCommand(stringValue(data, "command"))
	case event.WorkflowCompleted:
		if a.addPackOutput(ev, data) {
			return true
		}
		a.completeWorkflow(data, ev.Timestamp)
	case event.ModelToolCall:
		callID := firstString(data, "call_id", "id")
		toolName := firstString(data, "tool", "name")
		section := a.upsertToolActivity(callID, toolName, stringValue(data, "node"), ev.RunID, ev.ParentRunID, ev.Timestamp)
		section.Source = ev.Source
		section.Raw = prettyEventData(ev.Data)
		phase := stringValue(data, "phase")
		if phase == "end" {
			section.Status = "queued"
		} else {
			section.Status = "preparing"
		}
		appendActivityEvent(section, ev)
	case event.ToolStarted, event.ToolOutput, event.ToolCompleted, event.ToolFailed, event.PolicyAllowed, event.PolicyDenied:
		callID := firstString(data, "call_id", "id")
		toolName := firstString(data, "tool", "name")
		section := a.upsertToolActivity(callID, toolName, stringValue(data, "node"), ev.RunID, ev.ParentRunID, ev.Timestamp)
		section.Source = ev.Source
		if actor := stringValue(data, "agent"); actor != "" {
			section.Actor = actor
		}
		section.Raw = prettyEventData(ev.Data)
		if output := stringValue(data, "output"); output != "" {
			section.Text = strings.TrimSpace(output)
		}
		if message := firstString(data, "error", "reason"); message != "" {
			section.Text = message
		}
		if ev.Type != event.PolicyAllowed {
			section.Status = stringValue(data, "status")
		}
		if section.Status == "" {
			section.Status = map[string]string{event.ToolStarted: "running", event.ToolOutput: "running", event.ToolCompleted: "complete", event.ToolFailed: "failed", event.PolicyAllowed: "running", event.PolicyDenied: "denied"}[ev.Type]
		}
		section.Duration = durationValue(data)
		if ev.Type == event.ToolCompleted || ev.Type == event.ToolFailed || ev.Type == event.PolicyDenied {
			section.Completed = true
			section.CompletedAt = ev.Timestamp
			if strings.HasPrefix(toolName, "lifecycle.") {
				a.invalidateProject()
			}
		}
		appendActivityEvent(section, ev)
		if ev.Type == event.ToolFailed || ev.Type == event.PolicyDenied {
			message := section.Text
			if !hasVisibleContent(message) {
				message = section.Status
			}
			failureID := section.CallID
			if failureID == "" {
				failureID = section.ID
			}
			if a.failureNotified == nil {
				a.failureNotified = map[string]bool{}
			}
			if !a.failureNotified[failureID] && !a.lastIsError(message) {
				a.addLegacy("error", section.Title+": "+message)
			}
			a.failureNotified[failureID] = true
		}
	default:
		return false
	}
	a.noteOutput()
	return true
}

func (a *App) addWorkflowCommand(command string) {
	command = strings.TrimSpace(command)
	if command == "" {
		return
	}
	for i := len(a.blocks) - 1; i >= 0; i-- {
		if a.blocks[i].Kind == "user" {
			if a.blocks[i].Text == command {
				return
			}
			break
		}
	}
	a.addLegacy("user", command)
}

func (a *App) appendStream(kind, runID, requestID, text string, at time.Time) {
	if text == "" {
		return
	}
	section := a.modelBlock(kind, runID, requestID)
	if section == nil {
		if !hasVisibleContent(text) {
			return
		}
		id := kind + ":" + runID + ":" + requestID
		if runID == "" && requestID == "" {
			id = fmt.Sprintf("%s:local:%d", kind, len(a.blocks))
		}
		a.appendBlock(block{ID: id, RunID: runID, Kind: kind, Role: "assistant", Status: "streaming", StartedAt: at})
		section = &a.blocks[len(a.blocks)-1]
	}
	section.Text += text
	section.Status = "streaming"
	section.Completed = false
	a.noteOutput()
}

func (a *App) completeModel(runID, requestID, completeText string, at time.Time) {
	if section := a.modelBlock("assistant", runID, requestID); section != nil {
		// The provider's completed text is authoritative when supplied; this
		// repairs duplicated, omitted, or normalized stream fragments.
		if completeText != "" {
			section.Text = completeText
		}
		section.Status, section.Completed, section.CompletedAt = "complete", true, at
		section.ChangedAt = at
		if !section.StartedAt.IsZero() {
			section.Duration = at.Sub(section.StartedAt)
		}
		applyCollapseDefault(section, a.lay.Conversation)
	} else if completeText != "" {
		section := block{ID: "assistant:" + runID + ":" + requestID, RunID: runID, Kind: "assistant", Role: "assistant", Text: completeText, Status: "complete", Completed: true, CompletedAt: at}
		applyCollapseDefault(&section, a.lay.Conversation)
		a.appendBlock(section)
	}
	if section := a.modelBlock("thinking", runID, requestID); section != nil {
		if !hasVisibleContent(section.Text) {
			a.removeBlock(section.ID)
			return
		}
		section.Status, section.Completed, section.CompletedAt = "complete", true, at
		section.ChangedAt = at
		applyCollapseDefault(section, a.lay.Conversation)
	}
}

func (a *App) completeAgentTurn(ev event.Event, data map[string]any) {
	requestID := stringValue(data, "request_id")
	agentName := displayIdentifier(stringValue(data, "agent"))
	if agentName == "" {
		agentName = "Agent"
	}
	if reasoning := stringValue(data, "reasoning"); hasVisibleContent(reasoning) {
		section := block{
			ID: "agent-reasoning:" + ev.RunID + ":" + requestID, RunID: ev.RunID,
			Kind: "thinking", Role: "assistant", Title: agentName + " reasoning", Text: reasoning,
			Status: "complete", Completed: true, CompletedAt: ev.Timestamp,
		}
		applyCollapseDefault(&section, a.lay.Conversation)
		a.appendBlock(section)
	}
	tools := stringSliceValue(data, "tools")
	text := formatStructuredText(stringValue(data, "text"))
	if work := summarizeToolNames(tools); work != "" {
		if !hasVisibleContent(text) {
			text = "Work: " + work
		}
	}
	if !hasVisibleContent(text) {
		return
	}
	section := block{
		ID: "agent-turn:" + ev.RunID + ":" + requestID, RunID: ev.RunID,
		Kind: "assistant", Role: "assistant", Title: agentName, Text: text,
		Status: "complete", Completed: true, CompletedAt: ev.Timestamp,
	}
	applyCollapseDefault(&section, a.lay.Conversation)
	a.appendBlock(section)
}

func (a *App) completeWorkflowNode(ev event.Event) {
	data := eventData(ev.Data)
	if stringValue(data, "type") != "tool" {
		return
	}
	toolName := stringValue(data, "tool")
	if toolName == "lifecycle.status" {
		return
	}
	text := summarizeWorkflowResult(data["result"])
	if text == "" {
		text = "Completed " + displayIdentifier(toolName)
	}
	section := block{
		ID: "workflow-step:" + ev.RunID + ":" + stringValue(data, "node"), RunID: ev.RunID,
		Kind: "workflow", Role: "assistant", Title: displayIdentifier(stringValue(data, "node")), Text: text,
		Status: "complete", Completed: true, CompletedAt: ev.Timestamp, Duration: durationValue(data),
	}
	applyCollapseDefault(&section, a.lay.Conversation)
	a.appendBlock(section)
}

func (a *App) completeWorkflow(data map[string]any, at time.Time) {
	name := stringValue(data, "workflow")
	operations := integerValue(data, "operations")
	text := fmt.Sprintf("Completed %d operations. Detailed activity is available in the inspector.", operations)
	section := block{
		ID: fmt.Sprintf("workflow-complete:%s:%d", name, at.UnixNano()), Kind: "workflow", Role: "assistant",
		Title: displayIdentifier(name), Text: text, Status: "complete", Completed: true, CompletedAt: at,
	}
	applyCollapseDefault(&section, a.lay.Conversation)
	a.appendBlock(section)
}

func (a *App) discardIncompleteModelBlocks() {
	out := a.blocks[:0]
	for _, section := range a.blocks {
		if isBufferedModelBlock(section) {
			continue
		}
		out = append(out, section)
	}
	a.blocks = out
}

func (a *App) restoreBlocks(fresh []block) {
	for _, b := range a.blocks {
		if b.artifact != nil {
			fresh = append(fresh, b)
		}
	}
	a.blocks = fresh
}

func (a *App) reconcileTranscriptFromSession() {
	if a.sess == nil {
		return
	}
	fresh := hydrateTranscript(a.sess.Messages, a.lay.Conversation)
	currentIndex := 0
	for _, expected := range fresh {
		matched := false
		for currentIndex < len(a.blocks) {
			current := a.blocks[currentIndex]
			currentIndex++
			if transcriptBlocksMatch(current, expected) {
				matched = true
				break
			}
		}
		if !matched {
			a.restoreBlocks(fresh)
			return
		}
	}
	for _, section := range a.blocks {
		if isBufferedModelBlock(section) {
			a.restoreBlocks(fresh)
			return
		}
	}
}

func isBufferedModelBlock(section block) bool {
	return (section.Kind == "assistant" || section.Kind == "thinking") && !section.Completed
}

func transcriptBlocksMatch(current, expected block) bool {
	return current.Kind == expected.Kind && current.Title == expected.Title && current.Text == expected.Text && current.CallID == expected.CallID && current.Completed == expected.Completed
}

func isTranscriptEventType(eventType string) bool {
	switch eventType {
	case event.ModelTextDelta, event.ModelReasonDelta, event.ModelCompleted, event.AgentTurnCompleted, event.WorkflowStarted, event.WorkflowCompleted, event.ModelToolCall,
		event.ToolStarted, event.ToolOutput, event.ToolCompleted, event.ToolFailed, event.PolicyAllowed, event.PolicyDenied:
		return true
	default:
		return false
	}
}

func stringSliceValue(data map[string]any, key string) []string {
	values, _ := data[key].([]any)
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok && text != "" {
			out = append(out, text)
		}
	}
	return out
}

func integerValue(data map[string]any, key string) int {
	switch value := data[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return 0
	}
}

func summarizeToolNames(tools []string) string {
	counts := map[string]int{}
	var order []string
	for _, toolName := range tools {
		if counts[toolName] == 0 {
			order = append(order, toolName)
		}
		counts[toolName]++
	}
	parts := make([]string, 0, len(order))
	for _, toolName := range order {
		label := toolName
		if counts[toolName] > 1 {
			label += fmt.Sprintf(" (%d)", counts[toolName])
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

func formatStructuredText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	var value any
	if json.Unmarshal([]byte(text), &value) != nil {
		return text
	}
	lines := structuredLines(value, 0)
	if len(lines) == 0 {
		return text
	}
	return strings.Join(lines, "\n")
}

func structuredLines(value any, depth int) []string {
	indent := strings.Repeat("  ", depth)
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var lines []string
		for _, key := range keys {
			child := typed[key]
			if scalar, ok := structuredScalar(child); ok {
				lines = append(lines, indent+displayIdentifier(key)+": "+scalar)
				continue
			}
			lines = append(lines, indent+displayIdentifier(key)+":")
			lines = append(lines, structuredLines(child, depth+1)...)
		}
		return lines
	case []any:
		var lines []string
		for _, child := range typed {
			if scalar, ok := structuredScalar(child); ok {
				lines = append(lines, indent+"- "+scalar)
				continue
			}
			lines = append(lines, indent+"-")
			lines = append(lines, structuredLines(child, depth+1)...)
		}
		return lines
	default:
		if scalar, ok := structuredScalar(typed); ok {
			return []string{indent + scalar}
		}
		return nil
	}
}

func structuredScalar(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "none", true
	case string:
		return typed, true
	case float64, bool:
		return fmt.Sprint(typed), true
	default:
		return "", false
	}
}

func summarizeWorkflowResult(value any) string {
	var decoded any
	switch typed := value.(type) {
	case string:
		if json.Unmarshal([]byte(typed), &decoded) != nil {
			return clipRunes(typed, 320)
		}
	default:
		decoded = typed
	}
	var summaries []string
	collectWorkflowSummaries(decoded, &summaries)
	if len(summaries) > 3 {
		summaries = summaries[:3]
	}
	return strings.Join(summaries, "\n")
}

func collectWorkflowSummaries(value any, summaries *[]string) {
	if len(*summaries) >= 4 {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		keys := []string{"summary", "message", "prompt", "title", "verdict", "status"}
		for _, key := range keys {
			if text, ok := typed[key].(string); ok && hasVisibleContent(text) {
				*summaries = append(*summaries, displayIdentifier(key)+": "+clipRunes(text, 240))
			}
		}
		for key, child := range typed {
			if key != "summary" && key != "message" && key != "prompt" && key != "title" && key != "verdict" && key != "status" {
				collectWorkflowSummaries(child, summaries)
			}
		}
	case []any:
		for _, child := range typed {
			collectWorkflowSummaries(child, summaries)
		}
	}
}

func (a *App) modelBlock(kind, runID, requestID string) *block {
	for i := len(a.blocks) - 1; i >= 0; i-- {
		section := &a.blocks[i]
		if section.Kind != kind || section.Completed || section.RunID != runID {
			continue
		}
		if requestID == "" || strings.HasSuffix(section.ID, ":"+requestID) {
			return section
		}
	}
	return nil
}

func (a *App) appendBlock(section block) {
	a.workCache = nil
	if section.AppearedAt.IsZero() {
		section.AppearedAt = time.Now()
	}
	a.blocks = append(a.blocks, section)
	a.noteOutput()
}

func (a *App) removeBlock(id string) {
	for i := range a.blocks {
		if a.blocks[i].ID == id {
			a.blocks = append(a.blocks[:i], a.blocks[i+1:]...)
			return
		}
	}
}

func isConversationBlock(section block) bool {
	switch section.Kind {
	case "user", "assistant", "thinking", "error", "warning", "workflow", "artifact":
		return true
	default:
		return false
	}
}

func hasVisibleContent(text string) bool {
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.In(r, unicode.Cf) {
			continue
		}
		return true
	}
	return false
}

func (a *App) noteOutput() {
	if a.chatList.Position.BeforeEnd {
		a.chatList.ScrollToEnd = false
		a.newOutput = true
		return
	}
	a.chatList.ScrollToEnd = true
	a.newOutput = false
}

func applyCollapseDefault(section *block, options uilayout.ConversationOptions) {
	if section.CollapseSet || !section.Completed {
		return
	}
	threshold := collapseLineThreshold(options, section.Kind)
	long := threshold > 0 && transcriptLineCount(section.Text) >= threshold
	switch section.Kind {
	case "thinking":
		section.Collapsed = options.AutoCollapseReasoning && long
	case "tool":
		section.Collapsed = options.AutoCollapseTools && long
	case "assistant":
		section.Collapsed = long
	}
}

func collapseLineThreshold(options uilayout.ConversationOptions, kind string) int {
	switch kind {
	case "assistant":
		return options.AssistantLineThreshold
	case "tool":
		return options.ToolLineThreshold
	case "thinking":
		return options.ReasoningLineThreshold
	default:
		return 0
	}
}

func transcriptLineCount(text string) int {
	if text == "" {
		return 0
	}
	lines := strings.Count(text, "\n") + 1
	// A practical pre-layout estimate also catches long prose paragraphs.
	if wrapped := (utf8.RuneCountInString(text) + 87) / 88; wrapped > lines {
		lines = wrapped
	}
	return lines
}

func previewText(text string, lines int) string {
	if lines <= 0 {
		lines = 3
	}
	const charsPerLine = 88
	limit := lines * charsPerLine
	runes := []rune(text)
	truncated := false
	if len(runes) > limit {
		runes = runes[:limit]
		truncated = true
	}
	parts := strings.Split(string(runes), "\n")
	if len(parts) > lines {
		parts = parts[:lines]
		truncated = true
	}
	preview := strings.TrimSpace(strings.Join(parts, "\n"))
	if truncated {
		preview += "…"
	}
	return preview
}

func eventData(raw json.RawMessage) map[string]any {
	var data map[string]any
	_ = json.Unmarshal(raw, &data)
	return data
}

func stringValue(data map[string]any, key string) string {
	value, _ := data[key].(string)
	return value
}

func firstString(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := stringValue(data, key); value != "" {
			return value
		}
	}
	return ""
}

func durationValue(data map[string]any) time.Duration {
	if ms, ok := data["duration_ms"].(float64); ok {
		return time.Duration(ms * float64(time.Millisecond))
	}
	if value := stringValue(data, "duration"); value != "" {
		duration, _ := time.ParseDuration(value)
		return duration
	}
	return 0
}
