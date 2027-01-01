package gui

import (
	"context"
	"encoding/json"
	"time"

	"forge/internal/event"
	"forge/internal/runtime"
)

// Only fixed labels and event coordinates cross into the sidebar. Never keep
// a child message, error string, command argument or model response here.
type observation struct {
	id, run, parent, child, kind string
	at                           time.Time
	seq                          int64
	state, reason                string
}

const (
	decision     = "Decision"
	failure      = "Failed"
	blocked      = "Blocked"
	waiting      = "Waiting"
	running      = "Running"
	unread       = "Unread"
	complete     = "Complete"
	stale        = "Stale"
	unknown      = "Unknown"
	disconnected = "Disconnected"
)

var attentionTypes = []string{
	event.AgentStarted, event.AgentCompleted, event.GraphStarted, event.GraphCompleted,
	event.ErrorEvent, event.ModelRetry, event.ModelReqCompleted, event.PolicyDenied, event.ArtifactRecorded,
}

func observeActivity(rt *runtime.Runtime, ev event.Event, history bool) (string, observation) {
	if ev.ID == "" || ev.RunID == "" || ev.SessionID == "" || ev.Timestamp.IsZero() {
		return "", observation{}
	}
	root := ev.SessionID
	o := observation{kind: ev.Type, id: ev.ID, run: ev.RunID, parent: ev.ParentRunID, at: ev.Timestamp, seq: ev.Sequence}
	if ev.ConversationSessionID != "" && ev.ConversationSessionID != ev.SessionID {
		// Tool receipts carry the conversation ID without a parent run ID.
		if ev.ParentRunID == "" && ev.Type != event.PolicyDenied && ev.Type != event.ArtifactRecorded {
			return "", observation{}
		}
		root, o.child = ev.ConversationSessionID, ev.SessionID
	}
	switch ev.Type {
	case event.AgentStarted:
		o.state, o.reason = running, "Agent started"
	case event.GraphStarted:
		o.state, o.reason = running, "Graph started"
	case event.ModelReqCompleted:
		o.state, o.reason = running, "Model request ended. No run result yet"
	case event.ModelRetry:
		o.state, o.reason = waiting, "Model retry scheduled"
	case event.PolicyDenied:
		o.state, o.reason = blocked, "Tool access denied"
	case event.ErrorEvent:
		o.state, o.reason = failure, "Run reported an error"
		var data struct{ Error string }
		if len(ev.Data) <= 4096 && json.Unmarshal(ev.Data, &data) == nil && (data.Error == context.Canceled.Error() || data.Error == context.DeadlineExceeded.Error()) {
			o.reason = "Run interrupted"
		}
	case event.GraphCompleted:
		o.state, o.reason = complete, "Graph completed"
	case event.AgentCompleted:
		var data struct{ Status string }
		if len(ev.Data) > 4096 || json.Unmarshal(ev.Data, &data) != nil {
			return "", observation{}
		}
		switch data.Status {
		case "complete":
			o.state, o.reason = complete, "Agent completed"
		case "failed":
			o.state, o.reason = failure, "Agent reported failure"
		default:
			return "", observation{}
		}
	case event.ArtifactRecorded:
		r, ok := runtime.ArtifactFromEvent(ev)
		if !ok || !rt.LocalArtifact(r) {
			return "", observation{}
		}
		switch r.Status {
		case "awaiting approval":
			o.state, o.reason = decision, "Validation requested approval"
		case "failed":
			o.state, o.reason = blocked, "Failed "+r.Kind+" recorded"
		default:
			return "", observation{}
		}
	default:
		return "", observation{}
	}
	if history && (o.state == running || o.state == waiting) {
		o.state = stale
	}
	return root, o
}

func (o observation) newer(old observation) bool {
	if old.id == o.id {
		return false
	}
	if !o.at.Equal(old.at) {
		return o.at.After(old.at)
	}
	if o.seq != old.seq {
		return o.seq > old.seq
	}
	return o.id > old.id
}

func (o observation) priority() int {
	switch o.state {
	case decision:
		return 6
	case blocked:
		return 5
	case failure:
		return 4
	case waiting:
		return 3
	case unread:
		return 2
	case stale:
		return 1
	}
	return 0
}

type sessionActivity struct {
	root, shown, closedGraph observation
	finished                 map[string]bool
	children                 map[string]observation
	snoozed, until           time.Time
}

func (s *sessionActivity) refresh() {
	s.shown = s.root
	for _, child := range s.children {
		if child.state == complete {
			continue
		}
		if child.priority() > s.shown.priority() || child.priority() == s.shown.priority() && (s.shown.child == "" || child.newer(s.shown)) {
			s.shown = child
		}
	}
}

func (s *sessionActivity) update(o observation, unseen bool) {
	prev := s.root
	if o.child != "" {
		prev = s.children[o.child]
		if o.parent == "" && prev.run == o.run {
			o.parent = prev.parent
		}
		if s.finished[o.parent] || (o.parent == "" && s.closedGraph.id != "" && !o.newer(s.closedGraph)) {
			return
		}
	}
	if o.child == "" && o.kind == event.GraphCompleted {
		if s.finished == nil {
			s.finished = make(map[string]bool)
		}
		s.finished[o.run] = true
		if o.newer(s.closedGraph) {
			s.closedGraph = o
		}
		// Only tool receipts without a known graph need the time fallback.
		for id, c := range s.children {
			if c.parent == o.run || (c.parent == "" && !c.newer(o)) {
				delete(s.children, id)
			}
		}
		s.refresh()
	}
	if !o.newer(prev) {
		return
	}
	// Progress, retries and successful returns cannot approve a validation.
	if prev.run == o.run && prev.state == decision && (o.state == complete || o.state == running || o.state == waiting || o.state == stale) {
		return
	}
	if o.state == complete && o.child == "" && unseen {
		o.state = unread
	}
	if o.child == "" {
		s.root = o
	} else {
		if s.children == nil {
			s.children = make(map[string]observation)
		}
		s.children[o.child] = o
	}
	if (o.state == decision || o.state == failure || o.state == blocked) && o.at.After(s.snoozed) {
		s.until = time.Time{}
	}
	s.refresh()
}

type attentionView struct {
	previous    overlayKind
	focus       focusOwner
	detail      string
	rows        map[string]*sessionActivity
	offline     bool
	unsubscribe func()
	cursor      string
}

func (a *App) recordObservation(root string, o observation, live bool) {
	if root == "" {
		return
	}
	if a.attention.rows == nil {
		a.attention.rows = make(map[string]*sessionActivity)
	}
	s := a.attention.rows[root]
	if s == nil {
		s = &sessionActivity{}
		a.attention.rows[root] = s
	}
	s.update(o, live && root != a.SessionID())
}

// Subscribe before replay. The inbox buffers concurrent live events and the
// per-source timestamp and sequence checks reject older observations.
func (a *App) watchActivity() {
	rt := a.rt
	started := time.Now()
	ch, stop := rt.Events.SubscribeReliable(event.EventFilter{Types: attentionTypes}, 512)
	a.attention.unsubscribe = stop
	a.worker(func(ctx context.Context) {
		events, err := rt.Store.RecentSessionEvents(ctx, attentionTypes, 2048)
		type entry struct {
			root string
			o    observation
		}
		var history []entry
		for _, ev := range events {
			root, o := observeActivity(rt, ev, ev.Timestamp.Before(started))
			if root != "" {
				history = append(history, entry{root, o})
			}
		}
		a.post(func() {
			a.attention.offline = err != nil
			for _, item := range history {
				a.recordObservation(item.root, item.o, !item.o.at.Before(started))
			}
		})
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-ch:
				if !ok {
					a.post(func() { a.attention.offline = true })
					return
				}
				root, o := observeActivity(rt, ev, false)
				if root != "" {
					a.post(func() {
						a.attention.offline = false
						a.recordObservation(root, o, true)
					})
				}
			}
		}
	})
}
