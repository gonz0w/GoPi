package store

import (
	"context"
	"slices"
	"sort"
	"sync"

	"forge/internal/event"
	"forge/internal/session"
)

type Memory struct {
	mu          sync.Mutex
	sessions    map[string]*session.Session
	runs        map[string]Run
	events      []event.Event
	checkpoints []Checkpoint
}

func NewMemory() *Memory {
	return &Memory{
		sessions: map[string]*session.Session{},
		runs:     map[string]Run{},
	}
}

func (m *Memory) SaveSession(_ context.Context, s *session.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = cloneSession(s)
	return nil
}

func (m *Memory) LoadSession(_ context.Context, id string) (*session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, nil
	}
	return cloneSession(s), nil
}

func (m *Memory) LatestSession(_ context.Context) (*session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *session.Session
	for _, s := range m.sessions {
		if s.ParentSessionID != "" {
			continue
		}
		if best == nil || s.UpdatedAt.After(best.UpdatedAt) || (s.UpdatedAt.Equal(best.UpdatedAt) && s.ID < best.ID) {
			best = cloneSession(s)
		}
	}
	return best, nil
}

func (m *Memory) ListSessions(_ context.Context, limit int) ([]*session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*session.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s.ParentSessionID != "" {
			continue
		}
		cp := cloneSession(s)
		cp.Preview = s.FirstUser()
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return sessionLess(out[i], out[j])
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func cloneSession(s *session.Session) *session.Session {
	cp := *s
	if s.PinnedAt != nil {
		pinned := *s.PinnedAt
		cp.PinnedAt = &pinned
	}
	cp.Messages = append(s.Messages[:0:0], s.Messages...)
	for i := range cp.Messages {
		cp.Messages[i].ToolCalls = append(cp.Messages[i].ToolCalls[:0:0], cp.Messages[i].ToolCalls...)
		for j := range cp.Messages[i].ToolCalls {
			arguments := cp.Messages[i].ToolCalls[j].Arguments
			cp.Messages[i].ToolCalls[j].Arguments = append(arguments[:0:0], arguments...)
		}
	}
	cp.History = append(s.History[:0:0], s.History...)
	if s.Metadata != nil {
		cp.Metadata = make(map[string]string, len(s.Metadata))
		for key, value := range s.Metadata {
			cp.Metadata[key] = value
		}
	}
	return &cp
}

func (m *Memory) DeleteSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteSessionLocked(id)
	return nil
}

func (m *Memory) PruneSessions(_ context.Context, keep int, protect string, held ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if keep < 0 {
		keep = 0
	}
	type row struct {
		id     string
		pinned bool
		has    bool
	}
	all := make([]row, 0, len(m.sessions))
	for id, s := range m.sessions {
		if s.ParentSessionID != "" {
			continue
		}
		all = append(all, row{id: id, pinned: s.PinnedAt != nil, has: s.HasConversation()})
	}
	sort.Slice(all, func(i, j int) bool {
		return sessionLess(m.sessions[all[i].id], m.sessions[all[j].id])
	})
	kept := 0
	for _, r := range all {
		if r.pinned || slices.Contains(held, r.id) {
			continue
		}
		if r.id == protect {
			if r.has {
				kept++
			}
			continue
		}
		if !r.has {
			m.deleteSessionLocked(r.id)
			continue
		}
		if kept < keep {
			kept++
			continue
		}
		m.deleteSessionLocked(r.id)
	}
	return nil
}

func sessionLess(a, b *session.Session) bool {
	if (a.PinnedAt != nil) != (b.PinnedAt != nil) {
		return a.PinnedAt != nil
	}
	if a.PinnedAt != nil && !a.PinnedAt.Equal(*b.PinnedAt) {
		return a.PinnedAt.After(*b.PinnedAt)
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	return a.ID < b.ID
}

func (m *Memory) deleteSessionLocked(id string) {
	dropSessions := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for sid, sess := range m.sessions {
			if !dropSessions[sid] && dropSessions[sess.ParentSessionID] {
				dropSessions[sid] = true
				changed = true
			}
		}
	}
	for sid := range dropSessions {
		delete(m.sessions, sid)
	}
	dropRuns := map[string]bool{}
	for rid, r := range m.runs {
		if dropSessions[r.SessionID] {
			dropRuns[rid] = true
			delete(m.runs, rid)
		}
	}
	evs := m.events[:0]
	for _, e := range m.events {
		drop := dropSessions[e.ConversationSessionID] || dropSessions[e.SessionID] && e.ConversationSessionID == ""
		if !drop {
			evs = append(evs, e)
		}
	}
	m.events = evs
	cks := m.checkpoints[:0]
	for _, c := range m.checkpoints {
		if !dropRuns[c.RunID] {
			cks = append(cks, c)
		}
	}
	m.checkpoints = cks
}

func (m *Memory) SaveRun(_ context.Context, r Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[r.ID] = r
	return nil
}

func (m *Memory) LoadRun(_ context.Context, id string) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return nil, nil
	}
	cp := r
	return &cp, nil
}

func (m *Memory) SaveEvent(_ context.Context, e event.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	targetSessionID := e.ConversationSessionID
	if targetSessionID == "" {
		targetSessionID = e.SessionID
	}
	if _, ok := m.sessions[targetSessionID]; !ok {
		return nil
	}
	m.events = append(m.events, e)
	return nil
}

func (m *Memory) ListEvents(_ context.Context, runID string) ([]event.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []event.Event
	for _, e := range m.events {
		if runID == "" || e.RunID == runID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) ListConversationEvents(_ context.Context, sessionID string) ([]event.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []event.Event
	for _, ev := range m.events {
		if ev.SessionID == sessionID || ev.ConversationSessionID == sessionID {
			out = append(out, ev)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Timestamp.Equal(out[j].Timestamp) {
			return out[i].Timestamp.Before(out[j].Timestamp)
		}
		return out[i].Sequence < out[j].Sequence
	})
	return out, nil
}

func (m *Memory) SaveCheckpoint(_ context.Context, c Checkpoint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkpoints = append(m.checkpoints, c)
	return nil
}

func (m *Memory) LatestCheckpoint(_ context.Context, runID string) (*Checkpoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *Checkpoint
	for i := range m.checkpoints {
		c := &m.checkpoints[i]
		if c.RunID != runID {
			continue
		}
		if best == nil || c.Sequence >= best.Sequence {
			cp := *c
			best = &cp
		}
	}
	return best, nil
}

func (m *Memory) Close() error { return nil }
