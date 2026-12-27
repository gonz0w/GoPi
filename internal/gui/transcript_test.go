package gui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"forge/internal/event"
	uilayout "forge/internal/layout"
	"forge/internal/model"
	"forge/internal/session"
)

func TestHydrateTranscriptReconcilesParallelToolResults(t *testing.T) {
	options := uilayout.DefaultConversationOptions()
	sections := hydrateTranscript([]model.Message{
		{Role: "user", Content: "inspect"},
		{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "one", Name: "files.read"}, {ID: "two", Name: "files.read"}}},
		{Role: "tool", ToolCallID: "one", Name: "files.read", Content: "first"},
		{Role: "tool", ToolCallID: "two", Name: "files.read", Content: "second"},
	}, options)
	if len(sections) != 1 || sections[0].Kind != "user" {
		t.Fatalf("sections=%+v", sections)
	}
	activities := hydrateActivities([]model.Message{
		{Role: "user", Content: "inspect"},
		{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "one", Name: "files.read"}, {ID: "two", Name: "files.read"}}},
		{Role: "tool", ToolCallID: "one", Name: "files.read", Content: "first"},
		{Role: "tool", ToolCallID: "two", Name: "files.read", Content: "second"},
	})
	if len(activities) != 2 || activities[0].CallID != "one" || activities[0].Text != "first" || activities[1].CallID != "two" || activities[1].Text != "second" {
		t.Fatalf("activities=%+v", activities)
	}
}

func TestTranscriptEventsUpsertParallelToolsByCallID(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	now := time.Now()
	for _, item := range []struct {
		typ, id, tool, status, output string
	}{
		{event.ModelToolCall, "one", "read", "", ""},
		{event.ModelToolCall, "two", "read", "", ""},
		{event.ToolStarted, "two", "read", "running", ""},
		{event.ToolOutput, "one", "read", "running", "first"},
		{event.ToolCompleted, "one", "read", "complete", ""},
		{event.ToolOutput, "two", "read", "running", "second"},
		{event.ToolCompleted, "two", "read", "complete", ""},
	} {
		data, _ := json.Marshal(map[string]any{"call_id": item.id, "tool": item.tool, "status": item.status, "output": item.output, "phase": "start"})
		a.apply(event.Event{Type: item.typ, RunID: "run", Timestamp: now, Data: data})
	}
	if len(a.blocks) != 0 || len(a.activities) != 2 || a.activityByCall("one").Text != "first" || a.activityByCall("two").Text != "second" || !a.activityByCall("one").Completed || !a.activityByCall("two").Completed {
		t.Fatalf("blocks=%+v activities=%+v", a.blocks, a.activities)
	}
	if len(a.activityByCall("one").Events) != 3 || len(a.activityByCall("two").Events) != 4 {
		t.Fatalf("event history was not retained: %+v", a.activities)
	}
}

func TestGraphToolPolicyAndSandboxPhasesShareOneActivity(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	now := time.Now()
	events := []struct {
		typ  string
		data map[string]any
	}{
		{event.GraphNodeStarted, map[string]any{"node": "task-execute", "type": "tool", "tool": "shell.exec"}},
		{event.ToolStarted, map[string]any{"node": "task-execute", "call_id": "call", "tool": "shell.exec", "status": "running"}},
		{event.PolicyAllowed, map[string]any{"node": "task-execute", "call_id": "call", "tool": "shell.exec", "status": "allowed"}},
		{event.SandboxStarted, map[string]any{"node": "task-execute", "call_id": "call"}},
		{event.SandboxOutput, map[string]any{"node": "task-execute", "call_id": "call", "stdout": "tests passed", "exit": 0}},
		{event.SandboxCompleted, map[string]any{"node": "task-execute", "call_id": "call", "exit": 0}},
		{event.ToolOutput, map[string]any{"node": "task-execute", "call_id": "call", "tool": "shell.exec", "status": "running", "output": "tests passed"}},
		{event.ToolCompleted, map[string]any{"node": "task-execute", "call_id": "call", "tool": "shell.exec", "status": "complete"}},
		{event.GraphNodeDone, map[string]any{"node": "task-execute", "type": "tool", "tool": "shell.exec", "duration_ms": 25}},
	}
	for _, input := range events {
		raw, _ := json.Marshal(input.data)
		a.apply(event.Event{Type: input.typ, RunID: "graph", SessionID: "session", Timestamp: now, Data: raw})
	}
	if len(a.activities) != 1 {
		t.Fatalf("logical tool operation split into %d activities: %+v", len(a.activities), a.activities)
	}
	item := a.activities[0]
	if item.Kind != "tool" || item.NodeID != "task-execute" || item.CallID != "call" || item.Status != "complete" || item.Text != "tests passed" || len(item.Events) != len(events) {
		t.Fatalf("merged activity=%+v", item)
	}
}

func TestModelCompletionReconcilesStreamedText(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	delta, _ := json.Marshal(map[string]any{"request_id": "request", "text": "partial partial"})
	complete, _ := json.Marshal(map[string]any{"request_id": "request", "text": "complete"})
	a.apply(event.Event{Type: event.ModelTextDelta, RunID: "run", Timestamp: time.Now(), Data: delta})
	a.apply(event.Event{Type: event.ModelCompleted, RunID: "run", Timestamp: time.Now(), Data: complete})
	if len(a.blocks) != 1 || a.blocks[0].Text != "complete" || !a.blocks[0].Completed {
		t.Fatalf("blocks=%+v", a.blocks)
	}
}

func TestCollapseDefaultsNeverHideActiveAssistant(t *testing.T) {
	options := uilayout.DefaultConversationOptions()
	options.AssistantLineThreshold = 2
	section := block{Kind: "assistant", Text: strings.Repeat("long text ", 50)}
	applyCollapseDefault(&section, options)
	if section.Collapsed {
		t.Fatal("active stream collapsed")
	}
	section.Completed = true
	applyCollapseDefault(&section, options)
	if !section.Collapsed {
		t.Fatal("completed long assistant was not collapsed")
	}
	preview := previewText(section.Text, 2)
	if len([]rune(preview)) > 2*88+1 {
		t.Fatalf("preview was not bounded: %d", len([]rune(preview)))
	}
}

func TestCollapseDefaultsUseExactThresholdForEveryTextSection(t *testing.T) {
	options := uilayout.DefaultConversationOptions()
	text := func(lines int) string {
		return strings.Repeat("line\n", lines-1) + "line"
	}
	for _, kind := range []string{"assistant", "tool", "thinking"} {
		short := block{Kind: kind, Text: text(34), Completed: true}
		applyCollapseDefault(&short, options)
		if short.Collapsed {
			t.Errorf("%s collapsed at 34 lines", kind)
		}

		long := block{Kind: kind, Text: text(35), Completed: true}
		applyCollapseDefault(&long, options)
		if !long.Collapsed {
			t.Errorf("%s remained open at 35 lines", kind)
		}
	}
}

func TestCollapseDefaultsHonorSectionOptionsAndManualState(t *testing.T) {
	options := uilayout.DefaultConversationOptions()
	options.AutoCollapseTools = false
	options.AutoCollapseReasoning = false
	text := strings.Repeat("line\n", 34) + "line"
	for _, kind := range []string{"tool", "thinking"} {
		section := block{Kind: kind, Text: text, Completed: true}
		applyCollapseDefault(&section, options)
		if section.Collapsed {
			t.Errorf("%s ignored disabled auto-collapse", kind)
		}
	}
	section := block{Kind: "assistant", Text: text, Completed: true, CollapseSet: true}
	applyCollapseDefault(&section, options)
	if section.Collapsed {
		t.Fatal("manual assistant state was overwritten")
	}
}

func TestStreamingModelBlocksRemainBufferedUntilComplete(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	a.appendStream("assistant", "run", "request", "# Partial", time.Now())
	if len(a.blocks) != 1 || !isBufferedModelBlock(a.blocks[0]) {
		t.Fatalf("streaming block=%+v", a.blocks)
	}
	a.completeModel("run", "request", "# Complete", time.Now())
	if isBufferedModelBlock(a.blocks[0]) || !a.blocks[0].Completed || a.blocks[0].Text != "# Complete" {
		t.Fatalf("completed block=%+v", a.blocks[0])
	}
}

func TestDiscardIncompleteModelBlocksKeepsCompletedContent(t *testing.T) {
	a := &App{blocks: []block{
		{Kind: "assistant", Text: "complete", Completed: true},
		{Kind: "thinking", Text: "partial"},
		{Kind: "tool", Text: "output"},
	}}
	a.discardIncompleteModelBlocks()
	if len(a.blocks) != 2 || a.blocks[0].Text != "complete" || a.blocks[1].Kind != "tool" {
		t.Fatalf("blocks=%+v", a.blocks)
	}
}

func TestGraphEventsMoveToInspectorAndKeepStatus(t *testing.T) {
	data, _ := json.Marshal(map[string]any{"graph": "build"})
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	a.apply(event.Event{Type: event.GraphStarted, Data: data})
	if len(a.blocks) != 0 || len(a.activities) != 1 || a.status != "Starting Build" {
		t.Fatalf("graph blocks=%+v activities=%+v status=%q", a.blocks, a.activities, a.status)
	}

	a.lay.Conversation.ShowGraphEvents = true
	a.apply(event.Event{Type: event.GraphStarted, Data: data})
	if len(a.blocks) != 0 || len(a.activities) != 1 {
		t.Fatalf("graph blocks=%+v activities=%+v", a.blocks, a.activities)
	}
}

func TestFinalizedAgentTurnAppearsAsFormattedConversation(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	data, _ := json.Marshal(map[string]any{
		"request_id": "request", "agent": "task-executor", "node": "task-execute",
		"reasoning": "Checked the implementation.",
		"text":      `{"settlement_input":{"summary":"Implemented pagination","evidence":[{"kind":"test","content":"go test ./..."}]}}`,
		"tools":     []string{"files.read", "shell.exec"},
	})
	a.apply(event.Event{Type: event.AgentTurnCompleted, RunID: "agent-run", ParentRunID: "graph-run", Timestamp: time.Now(), Data: data})
	if len(a.blocks) != 2 || a.blocks[0].Kind != "thinking" || a.blocks[1].Kind != "assistant" {
		t.Fatalf("blocks=%+v", a.blocks)
	}
	if a.blocks[1].Title != "Task Executor" || a.blocks[1].Status != "complete" || !strings.Contains(a.blocks[1].Text, "Summary: Implemented pagination") || strings.Contains(a.blocks[1].Text, "Work:") {
		t.Fatalf("agent response=%+v", a.blocks[1])
	}
}

func TestWorkflowTimelineShowsMeaningfulToolStepsOnly(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	started, _ := json.Marshal(map[string]any{"node": "task-execute", "type": "agent", "agent": "executor"})
	a.apply(event.Event{Type: event.GraphNodeStarted, RunID: "graph", Timestamp: time.Now(), Data: started})
	if a.status != "Executor - Task Execute" {
		t.Fatalf("status=%q", a.status)
	}
	statusDone, _ := json.Marshal(map[string]any{"node": "execute-status", "type": "tool", "tool": "lifecycle.status", "result": `{}`})
	a.apply(event.Event{Type: event.GraphNodeDone, RunID: "graph", Timestamp: time.Now(), Data: statusDone})
	if len(a.blocks) != 0 {
		t.Fatalf("status probe became conversation content: %+v", a.blocks)
	}
	claimDone, _ := json.Marshal(map[string]any{
		"node": "task-claim", "type": "tool", "tool": "lifecycle.task", "duration_ms": 25,
		"result": `{"task":{"title":"Add pagination","status":"active"}}`,
	})
	a.apply(event.Event{Type: event.GraphNodeDone, RunID: "graph", Timestamp: time.Now(), Data: claimDone})
	if len(a.blocks) != 1 || a.blocks[0].Kind != "workflow" || a.blocks[0].Title != "Task Claim" || !strings.Contains(a.blocks[0].Text, "Title: Add pagination") {
		t.Fatalf("workflow blocks=%+v", a.blocks)
	}
}

func TestWorkflowCompletionIsAcceptedAfterBusyClears(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	data, _ := json.Marshal(map[string]any{"workflow": "project-delivery", "operations": 7})
	a.apply(event.Event{Type: event.WorkflowCompleted, Timestamp: time.Now(), Data: data})
	if len(a.blocks) != 1 || a.blocks[0].Kind != "workflow" || a.blocks[0].Title != "Project Delivery" || !strings.Contains(a.blocks[0].Text, "7 operations") {
		t.Fatalf("completion block=%+v", a.blocks)
	}
}

func TestWhitespaceOnlyReasoningNeverCreatesVisibleBlock(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	a.appendStream("thinking", "run", "request", " \n\t\u200b", time.Now())
	if len(a.blocks) != 0 {
		t.Fatalf("whitespace reasoning created a block: %+v", a.blocks)
	}

	a.appendStream("thinking", "run", "request", "real thought", time.Now())
	a.appendStream("thinking", "run", "request", " \n", time.Now())
	a.completeModel("run", "request", "answer", time.Now())
	if len(a.blocks) != 2 || a.blocks[0].Kind != "thinking" || !hasVisibleContent(a.blocks[0].Text) {
		t.Fatalf("meaningful reasoning was not retained: %+v", a.blocks)
	}
}

func TestHydrateTranscriptRestoresPersistedReasoning(t *testing.T) {
	sections := hydrateTranscript([]model.Message{{Role: "assistant", Reasoning: "because", Content: "answer"}}, uilayout.DefaultConversationOptions())
	if len(sections) != 2 || sections[0].Kind != "thinking" || sections[0].Text != "because" || sections[1].Kind != "assistant" {
		t.Fatalf("sections=%+v", sections)
	}
}

func TestToolFailureIsInlineOnceAndRemainsInspectable(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	now := time.Now()
	for _, typ := range []string{event.PolicyDenied, event.ToolFailed} {
		data, _ := json.Marshal(map[string]any{"call_id": "call", "tool": "shell.exec", "status": "failed", "reason": "blocked", "error": "blocked"})
		a.apply(event.Event{Type: typ, RunID: "run", Timestamp: now, Data: data})
	}
	if len(a.activities) != 1 || len(a.blocks) != 1 || a.blocks[0].Kind != "error" {
		t.Fatalf("blocks=%+v activities=%+v", a.blocks, a.activities)
	}
}

func TestConversationIndicesExcludeOperationalAndEmptyBlocks(t *testing.T) {
	a := &App{blocks: []block{
		{Kind: "user", Text: "question"},
		{Kind: "tool", Text: "output"},
		{Kind: "thinking", Text: "\u200b \n"},
		{Kind: "assistant", Text: "answer"},
		{Kind: "workflow", Text: "project completed"},
	}}
	indices := a.conversationBlockIndices()
	if len(indices) != 3 || indices[0] != 0 || indices[1] != 3 || indices[2] != 4 {
		t.Fatalf("indices=%v", indices)
	}
}

func TestTranscriptEventsAreIgnoredOutsideActiveRun(t *testing.T) {
	data, _ := json.Marshal(map[string]any{"request_id": "request", "text": "late"})
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	a.apply(event.Event{Type: event.ModelTextDelta, RunID: "old", Data: data})
	if len(a.blocks) != 0 {
		t.Fatalf("idle transcript accepted delayed event: %+v", a.blocks)
	}
	a.busy = true
	a.cancelling = true
	a.apply(event.Event{Type: event.ModelTextDelta, RunID: "old", Data: data})
	if len(a.blocks) != 0 || a.status != "" {
		t.Fatalf("cancelling transcript accepted delayed event: %+v status=%q", a.blocks, a.status)
	}
}

func TestProjectedChildActivityReachesParentWithoutDraftConversation(t *testing.T) {
	sess := session.New("default", "fake")
	sess.ID = "parent"
	a := &App{sess: sess, busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	toolData, _ := json.Marshal(map[string]any{"call_id": "call", "tool": "files.read", "status": "running"})
	a.apply(event.Event{Type: event.ToolStarted, RunID: "agent", SessionID: "child", ConversationSessionID: "parent", Timestamp: time.Now(), Data: toolData})
	modelData, _ := json.Marshal(map[string]any{"request_id": "request", "text": "internal child response"})
	a.apply(event.Event{Type: event.ModelCompleted, RunID: "agent", SessionID: "child", ConversationSessionID: "parent", Timestamp: time.Now(), Data: modelData})
	if len(a.activities) != 1 || len(a.blocks) != 0 {
		t.Fatalf("activities=%+v blocks=%+v", a.activities, a.blocks)
	}
	a.apply(event.Event{Type: event.ToolStarted, RunID: "old", SessionID: "other", Timestamp: time.Now(), Data: toolData})
	if len(a.activities) != 1 {
		t.Fatalf("stale session event contaminated activity: %+v", a.activities)
	}
}

func TestPersistedEventsHydrateNormalizedActivity(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	now := time.Now()
	makeEvent := func(eventType string, data map[string]any) event.Event {
		raw, _ := json.Marshal(data)
		return event.Event{Type: eventType, RunID: "run", SessionID: "session", Timestamp: now, Data: raw}
	}
	events := []event.Event{
		makeEvent(event.GraphNodeStarted, map[string]any{"node": "read-config", "type": "tool", "tool": "files.read"}),
		makeEvent(event.ToolStarted, map[string]any{"node": "read-config", "call_id": "call", "tool": "files.read", "status": "running"}),
		makeEvent(event.ToolOutput, map[string]any{"node": "read-config", "call_id": "call", "tool": "files.read", "status": "running", "output": "config"}),
		makeEvent(event.ToolCompleted, map[string]any{"node": "read-config", "call_id": "call", "tool": "files.read", "status": "complete"}),
		makeEvent(event.GraphNodeDone, map[string]any{"node": "read-config", "type": "tool", "tool": "files.read"}),
	}
	activities := a.hydrateActivityEvents(events)
	if len(activities) != 1 || !activities[0].Historical || activities[0].Text != "config" || len(activities[0].Events) != len(events) {
		t.Fatalf("hydrated activities=%+v", activities)
	}
}

func TestRepeatedGraphNodeExecutionsRemainDistinct(t *testing.T) {
	a := &App{busy: true, lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	for execution := 1; execution <= 2; execution++ {
		started, _ := json.Marshal(map[string]any{"node": "retry", "type": "agent", "agent": "worker"})
		done, _ := json.Marshal(map[string]any{"node": "retry", "type": "agent", "agent": "worker", "duration_ms": execution})
		a.apply(event.Event{ID: fmt.Sprintf("start-%d", execution), Type: event.GraphNodeStarted, RunID: "graph", Sequence: int64(execution*2 - 1), Timestamp: time.Now(), Data: started})
		a.apply(event.Event{ID: fmt.Sprintf("done-%d", execution), Type: event.GraphNodeDone, RunID: "graph", Sequence: int64(execution * 2), Timestamp: time.Now(), Data: done})
	}
	if len(a.activities) != 2 || a.activities[0].ID == a.activities[1].ID || len(a.activities[0].Events) != 2 || len(a.activities[1].Events) != 2 {
		t.Fatalf("repeated node activities=%+v", a.activities)
	}
}

func TestWorkflowConversationBlocksHydrateFromEvents(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	now := time.Now()
	started, _ := json.Marshal(map[string]any{"command": "/go"})
	turn, _ := json.Marshal(map[string]any{"request_id": "request", "agent": "executor", "text": "Implemented pagination"})
	completed, _ := json.Marshal(map[string]any{"workflow": "project", "operations": 3})
	a.hydrateWorkflowBlocks([]event.Event{
		{Type: event.WorkflowStarted, Timestamp: now.Add(-time.Millisecond), Data: started},
		{Type: event.AgentTurnCompleted, RunID: "agent", Timestamp: now, Data: turn},
		{Type: event.WorkflowCompleted, Timestamp: now.Add(time.Millisecond), Data: completed},
	})
	if len(a.blocks) != 3 || a.blocks[0].Kind != "user" || a.blocks[1].Kind != "assistant" || a.blocks[2].Kind != "workflow" {
		t.Fatalf("hydrated workflow blocks=%+v", a.blocks)
	}
}

func TestMergeHydratedActivitiesPreservesMessageOutput(t *testing.T) {
	messages := []activityItem{{CallID: "call", Text: "complete output", Completed: true, Status: "complete"}}
	events := []activityItem{{CallID: "call", Status: "running"}}
	merged := mergeHydratedActivities(messages, events)
	if len(merged) != 1 || merged[0].Text != "complete output" || !merged[0].Completed || merged[0].Status != "complete" {
		t.Fatalf("merged=%+v", merged)
	}
}

func TestTranscriptReconciliationRepairsMissingTerminalEvents(t *testing.T) {
	options := uilayout.DefaultConversationOptions()
	sess := &session.Session{Messages: []model.Message{{Role: "user", Content: "question"}, {Role: "assistant", Content: "# Answer"}}}
	a := &App{
		sess: sess,
		lay:  uilayout.Layout{Conversation: options},
		blocks: []block{
			{Kind: "user", Role: "user", Text: "question", Status: "complete", Completed: true},
		},
	}
	a.reconcileTranscriptFromSession()
	if len(a.blocks) != 2 || a.blocks[1].Text != "# Answer" || !a.blocks[1].Completed {
		t.Fatalf("blocks=%+v", a.blocks)
	}
}

func TestNewOutputDoesNotStealScrollPosition(t *testing.T) {
	a := &App{lay: uilayout.Layout{Conversation: uilayout.DefaultConversationOptions()}}
	a.chatList.ScrollToEnd = true
	a.chatList.Position.BeforeEnd = true
	a.appendStream("assistant", "run", "request", "new", time.Now())
	if !a.newOutput || a.chatList.ScrollToEnd {
		t.Fatalf("newOutput=%v scrollToEnd=%v", a.newOutput, a.chatList.ScrollToEnd)
	}
}

func TestCopySelectionCopiesExactTextOnlyWhenChanged(t *testing.T) {
	a := &App{}
	a.copySelection("message", " selected text ")
	if a.clipText != " selected text " {
		t.Fatalf("clipboard text=%q", a.clipText)
	}
	a.clipText = ""
	a.copySelection("message", " selected text ")
	if a.clipText != "" {
		t.Fatalf("unchanged selection copied again: %q", a.clipText)
	}
	a.copySelection("message", "")
	a.copySelection("message", " selected text ")
	if a.clipText != " selected text " {
		t.Fatalf("reselected text=%q", a.clipText)
	}
}
