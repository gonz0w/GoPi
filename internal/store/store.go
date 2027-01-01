package store

import (
	"context"
	"time"

	"forge/internal/event"
	"forge/internal/session"
)

type Run struct {
	ID          string
	SessionID   string
	ParentRunID string
	Kind        string
	Name        string
	Status      string
	GraphPath   string
	GraphHash   string
	InputJSON   []byte
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Checkpoint struct {
	ID        string
	RunID     string
	NodeID    string
	Sequence  int
	StateJSON []byte
	CreatedAt time.Time
}

type Store interface {
	SaveSession(ctx context.Context, s *session.Session) error
	LoadSession(ctx context.Context, id string) (*session.Session, error)
	LatestSession(ctx context.Context) (*session.Session, error)
	ListSessions(ctx context.Context, limit int) ([]*session.Session, error)
	DeleteSession(ctx context.Context, id string) error
	PruneSessions(ctx context.Context, keep int, protect string, held ...string) error

	SaveRun(ctx context.Context, r Run) error
	LoadRun(ctx context.Context, id string) (*Run, error)

	SaveEvent(ctx context.Context, e event.Event) error
	ListEvents(ctx context.Context, runID string) ([]event.Event, error)
	ListConversationEvents(ctx context.Context, sessionID string) ([]event.Event, error)
	RecentSessionEvents(ctx context.Context, types []string, limit int) ([]event.Event, error)

	SaveCheckpoint(ctx context.Context, c Checkpoint) error
	LatestCheckpoint(ctx context.Context, runID string) (*Checkpoint, error)

	Close() error
}
