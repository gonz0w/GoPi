package session

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type Store interface {
	SaveSession(ctx context.Context, s *Session) error
	LoadSession(ctx context.Context, id string) (*Session, error)
	LatestSession(ctx context.Context) (*Session, error)
	ListSessions(ctx context.Context, limit int) ([]*Session, error)
	DeleteSession(ctx context.Context, id string) error
	PruneSessions(ctx context.Context, keep int, protect string, held ...string) error
}

type Manager struct {
	store Store
}

func NewManager(store Store) *Manager {
	return &Manager{store: store}
}

func (m *Manager) Create(ctx context.Context, agent, modelName string) (*Session, error) {
	s := New(agent, modelName)
	if err := m.store.SaveSession(ctx, s); err != nil {
		return nil, err
	}
	return s, nil
}

func (m *Manager) Get(ctx context.Context, id string) (*Session, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	s, err := m.store.LoadSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("session %s not found", id)
	}
	return s, nil
}

func (m *Manager) Save(ctx context.Context, s *Session) error {
	return m.store.SaveSession(ctx, s)
}

func (m *Manager) Latest(ctx context.Context) (*Session, error) {
	return m.store.LatestSession(ctx)
}

func (m *Manager) List(ctx context.Context, limit int) ([]*Session, error) {
	return m.store.ListSessions(ctx, limit)
}

func (m *Manager) Delete(ctx context.Context, id string) error {
	return m.DeleteSession(ctx, id)
}

func (m *Manager) RenameSession(ctx context.Context, id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("rename session: title is required")
	}
	s, err := m.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("rename session: %w", err)
	}
	s.Title = title
	s.UpdatedAt = time.Now().UTC()
	if err := m.store.SaveSession(ctx, s); err != nil {
		return fmt.Errorf("rename session %s: %w", id, err)
	}
	return nil
}

func (m *Manager) SetSessionPinned(ctx context.Context, id string, pinned bool) error {
	s, err := m.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("set session pinned: %w", err)
	}
	now := time.Now().UTC()
	if pinned {
		s.PinnedAt = &now
	} else {
		s.PinnedAt = nil
	}
	s.UpdatedAt = now
	if err := m.store.SaveSession(ctx, s); err != nil {
		return fmt.Errorf("set session %s pinned: %w", id, err)
	}
	return nil
}

func (m *Manager) DeleteSession(ctx context.Context, id string) error {
	if _, err := m.Get(ctx, id); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	if err := m.store.DeleteSession(ctx, id); err != nil {
		return fmt.Errorf("delete session %s: %w", id, err)
	}
	return nil
}

func (m *Manager) Prune(ctx context.Context, protect string) error {
	return m.store.PruneSessions(ctx, MaxKeep, protect)
}
