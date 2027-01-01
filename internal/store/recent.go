package store

import (
	"context"
	"slices"
	"strings"

	"forge/internal/event"
)

// RecentSessionEvents returns a bounded replay in insertion order. Skip
// orphaned conversation events left by successful graph child cleanup.
func (s *SQLite) RecentSessionEvents(ctx context.Context, types []string, limit int) ([]event.Event, error) {
	if len(types) == 0 || limit <= 0 {
		return nil, nil
	}
	args := make([]any, 0, len(types)+1)
	for _, typ := range types {
		args = append(args, typ)
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `
SELECT e.id,e.run_id,COALESCE(e.parent_run_id,''),e.session_id,COALESCE(e.conversation_session_id,''),e.sequence,e.timestamp,e.event_type,e.source,
 CASE WHEN length(CAST(e.payload_json AS BLOB)) <= 4096 THEN e.payload_json ELSE '' END
FROM events e JOIN sessions s ON s.id=e.session_id
WHERE e.event_type IN (?`+strings.Repeat(",?", len(types)-1)+`)
 AND COALESCE(s.parent_session_id,'')=COALESCE(e.conversation_session_id,'')
ORDER BY e.rowid DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events, err := scanConversationEvents(rows)
	slices.Reverse(events)
	return events, err
}

func (m *Memory) RecentSessionEvents(ctx context.Context, types []string, limit int) ([]event.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var events []event.Event
	for i := len(m.events) - 1; i >= 0 && len(events) < limit; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ev := m.events[i]
		s := m.sessions[ev.SessionID]
		if s == nil || s.ParentSessionID != ev.ConversationSessionID || !slices.Contains(types, ev.Type) {
			continue
		}
		if len(ev.Data) > 4096 {
			ev.Data = nil
		}
		events = append(events, ev)
	}
	slices.Reverse(events)
	return events, nil
}
