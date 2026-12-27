package session

import (
	"strings"
	"time"

	"forge/internal/id"
	"forge/internal/model"
)

const (
	MaxKeep    = 30
	MaxHistory = 30
)

type Session struct {
	ID              string            `json:"id"`
	ParentSessionID string            `json:"parent_session_id,omitempty"`
	Title           string            `json:"title,omitempty"`
	PinnedAt        *time.Time        `json:"pinned_at,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
	Agent           string            `json:"agent"`
	Model           string            `json:"model"`
	Messages        []model.Message   `json:"messages"`
	Usage           model.Usage       `json:"usage"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	History         []string          `json:"history,omitempty"`
	Preview         string            `json:"-"`
}

func NewChild(parentID, agent, modelName string) *Session {
	s := New(agent, modelName)
	s.ParentSessionID = parentID
	return s
}

func New(agent, modelName string) *Session {
	now := time.Now().UTC()
	return &Session{
		ID:        id.New(),
		CreatedAt: now,
		UpdatedAt: now,
		Agent:     agent,
		Model:     modelName,
		Metadata:  map[string]string{},
	}
}

func (s *Session) Add(m model.Message) {
	s.Messages = append(s.Messages, m)
	s.UpdatedAt = time.Now().UTC()
}

func (s *Session) AddToolResult(call model.ToolCall, content string) {
	s.Add(model.Message{
		Role:       "tool",
		Content:    content,
		ToolCallID: call.ID,
		Name:       call.Name,
	})
}

func (s *Session) HasSystem() bool {
	for _, m := range s.Messages {
		if m.Role == "system" {
			return true
		}
	}
	return false
}

func (s *Session) LastAssistant() string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if s.Messages[i].Role == "assistant" && s.Messages[i].Content != "" {
			return s.Messages[i].Content
		}
	}
	return ""
}

func (s *Session) HasConversation() bool {
	for _, m := range s.Messages {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			return true
		}
	}
	return false
}

func (s *Session) FirstUser() string {
	if s.Preview != "" {
		return s.Preview
	}
	for _, m := range s.Messages {
		if m.Role == "user" {
			if t := strings.TrimSpace(m.Content); t != "" {
				return t
			}
		}
	}
	return ""
}

func (s *Session) InputHistory() []string {
	if len(s.History) > 0 {
		out := make([]string, len(s.History))
		copy(out, s.History)
		return out
	}
	var h []string
	for _, m := range s.Messages {
		if m.Role == "user" {
			h = PushHistory(h, m.Content)
		}
	}
	return h
}

func PushHistory(hist []string, text string) []string {
	return PushHistoryLimit(hist, text, MaxHistory)
}

func PushHistoryLimit(hist []string, text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return hist
	}
	if n := len(hist); n > 0 && hist[n-1] == text {
		return hist
	}
	hist = append(hist, text)
	if limit <= 0 {
		limit = MaxHistory
	}
	if len(hist) > limit {
		hist = append([]string(nil), hist[len(hist)-limit:]...)
	}
	return hist
}
