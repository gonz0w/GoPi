package event

import (
	"encoding/json"
	"time"

	"forge/internal/id"
)

const (
	SessionCreated          = "session.created"
	AgentStarted            = "agent.started"
	AgentCompleted          = "agent.completed"
	AgentTurnCompleted      = "agent.turn.completed"
	ModelReqStarted         = "model.request.started"
	ModelReqCompleted       = "model.request.completed"
	ModelTextDelta          = "model.text.delta"
	ModelReasonDelta        = "model.reasoning.delta"
	ModelToolCall           = "model.tool_call"
	ModelCompleted          = "model.completed"
	ModelRetry              = "model.retry"
	ModelContextBudgeted    = "model.context.budgeted"
	RepositoryContextFrozen = "repository.context.frozen"
	ChangeRecorded          = "change.recorded"
	ArtifactRecorded        = "artifact.recorded"
	ToolStarted             = "tool.started"
	ToolOutput              = "tool.output"
	ToolCompleted           = "tool.completed"
	ToolFailed              = "tool.failed"
	GraphStarted            = "graph.started"
	GraphNodeStarted        = "graph.node.started"
	GraphNodeDone           = "graph.node.completed"
	GraphRoute              = "graph.route"
	GraphCompleted          = "graph.completed"
	WorkflowStarted         = "workflow.started"
	WorkflowCompleted       = "workflow.completed"
	SandboxStarted          = "sandbox.started"
	SandboxOutput           = "sandbox.output"
	SandboxCompleted        = "sandbox.completed"
	StateUpdated            = "state.updated"
	PolicyAllowed           = "policy.allowed"
	PolicyDenied            = "policy.denied"
	ErrorEvent              = "error"
)

type Event struct {
	ID                    string          `json:"id"`
	RunID                 string          `json:"run_id"`
	ParentRunID           string          `json:"parent_run_id,omitempty"`
	SessionID             string          `json:"session_id"`
	ConversationSessionID string          `json:"conversation_session_id,omitempty"`
	Type                  string          `json:"type"`
	Timestamp             time.Time       `json:"timestamp"`
	Source                string          `json:"source"`
	Sequence              int64           `json:"sequence"`
	Data                  json.RawMessage `json:"data,omitempty"`
}

func New(typ, source, runID, sessionID string, data any) Event {
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err == nil {
			raw = b
		}
	}
	return Event{
		ID:        id.NewLong(),
		RunID:     runID,
		SessionID: sessionID,
		Type:      typ,
		Timestamp: time.Now().UTC(),
		Source:    source,
		Data:      raw,
	}
}

func NewChild(typ, source, runID, parentRunID, sessionID string, data any) Event {
	ev := New(typ, source, runID, sessionID, data)
	ev.ParentRunID = parentRunID
	return ev
}

func ToConversation(ev Event, sessionID string) Event {
	if sessionID != "" && sessionID != ev.SessionID {
		ev.ConversationSessionID = sessionID
	}
	return ev
}
