package gui

import (
	"context"
	"strings"
	"time"

	"forge/internal/session"
)

func sessionTime(s *session.Session) time.Time {
	if s.UpdatedAt.IsZero() {
		return s.CreatedAt.Local()
	}
	return s.UpdatedAt.Local()
}

func sessionGroup(s *session.Session, now time.Time) string {
	if s.PinnedAt != nil {
		return "Pinned"
	}
	const date = "Jan 2, 2006"
	day := sessionTime(s).Format(date)
	switch day {
	case now.Local().Format(date):
		return "Today"
	case now.Local().AddDate(0, 0, -1).Format(date):
		return "Yesterday"
	}
	return day
}

func sessionTitle(s *session.Session) string {
	if s == nil {
		return "New session"
	}
	if title := strings.TrimSpace(s.Title); title != "" {
		return title
	}
	if title := strings.TrimSpace(s.FirstUser()); title != "" {
		return title
	}
	return "New session"
}

func filterSessions(sessions []*session.Session, query string) []*session.Session {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return sessions
	}
	filtered := make([]*session.Session, 0, len(sessions))
	for _, s := range sessions {
		haystack := strings.ToLower(strings.Join([]string{sessionTitle(s), s.FirstUser(), s.Preview, s.ID, s.Agent}, "\n"))
		if strings.Contains(haystack, query) {
			filtered = append(filtered, s)
		}
	}
	return filtered
}

func (a *App) visibleSessions() []*session.Session {
	return filterSessions(a.sessions, a.sessionEd.Text())
}

func (a *App) sessionByID(id string) *session.Session {
	if a.sess != nil && a.sess.ID == id {
		return a.sess
	}
	for _, s := range a.sessions {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (a *App) startSessionPick() {
	if len(a.sessions) == 0 {
		a.announceInfo("No sessions")
		return
	}
	items := make([]pickItem, 0, len(a.sessions))
	for _, s := range a.sessions {
		when := sessionTime(s).Format("2006-01-02 15:04")
		desc := s.ID + " · " + when + " · " + s.Agent
		if preview := strings.TrimSpace(s.FirstUser()); preview != "" && preview != strings.TrimSpace(s.Title) {
			desc = clipRunes(preview, 60) + " · " + desc
		}
		if s.PinnedAt != nil {
			desc = "pinned · " + desc
		}
		if a.sess != nil && s.ID == a.sess.ID {
			desc += " · current"
		}
		items = append(items, pickItem{ID: s.ID, Title: sessionTitle(s), Desc: desc})
	}
	a.openPick(pickSession, "Sessions", items)
}

func (a *App) loadSessionID(id string) {
	if a.busyReject("session") {
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	rt := a.rt
	current := a.sess
	a.worker(func(ctx context.Context) {
		if current != nil && current.ID != id {
			if err := rt.Sessions.Save(ctx, current); err != nil {
				a.post(func() { a.announceError(err.Error()) })
				return
			}
		}
		sess, err := rt.LoadSession(ctx, id)
		a.post(func() {
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.switchSession(sess)
		})
	})
}

func (a *App) newSessionAsync() {
	if a.busyReject("new session") || !a.canLeaveDraft() {
		return
	}
	rt, agentName, current := a.rt, a.agent, a.sess
	// Snapshot on the UI thread. The outgoing composer can still receive
	// edits before switchSession stashes it, even in a chat with no messages.
	held := make([]string, 0, len(a.drafts)+1)
	if current != nil {
		held = append(held, current.ID)
	}
	for owner := range a.drafts {
		held = append(held, owner.id)
	}
	a.worker(func(ctx context.Context) {
		if current != nil {
			if err := rt.Sessions.Save(ctx, current); err != nil {
				a.post(func() { a.announceError(err.Error()) })
				return
			}
		}
		sess, err := rt.NewSession(ctx, agentName, held...)
		a.post(func() {
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.switchSession(sess)
		})
	})
}

func (a *App) reloadSessions() {
	list, err := a.rt.ListSessions(a.ctx, 0)
	if err == nil {
		a.applySessionList(list)
	}
}

func (a *App) reloadSessionsAsync() {
	rt := a.rt
	a.worker(func(ctx context.Context) {
		list, err := rt.ListSessions(ctx, 0)
		a.post(func() {
			if err == nil {
				a.applySessionList(list)
			}
		})
	})
}

func (a *App) applySessionList(list []*session.Session) {
	a.sessions = list
	if a.sess == nil {
		return
	}
	for _, listed := range list {
		if listed.ID == a.sess.ID {
			a.refreshActiveSession(listed)
			return
		}
	}
}

func (a *App) refreshActiveSession(fresh *session.Session) {
	if a.sess == nil || fresh == nil || a.sess.ID != fresh.ID {
		return
	}
	a.sess.Title = fresh.Title
	a.sess.PinnedAt = fresh.PinnedAt
	a.sess.UpdatedAt = fresh.UpdatedAt
	a.sess.Preview = fresh.Preview
}

func (a *App) openSessionActions(id string) {
	if a.busy {
		a.openAttention(id, time.Now())
		return
	}
	s := a.sessionByID(id)
	if s == nil {
		return
	}
	a.sessionAction = id
	pinID, pinTitle, pinDesc := "pin", "Pin", "Keep this session at the top"
	if s.PinnedAt != nil {
		pinID, pinTitle, pinDesc = "unpin", "Unpin", "Return this session to recent order"
	}
	a.attention.previous, a.attention.focus = a.overlay, a.focusOwner
	a.openPick(pickSessionAction, sessionTitle(s), []pickItem{
		{ID: "attention", Title: "Activity details", Desc: "View or snooze local activity"},
		{ID: "rename", Title: "Rename", Desc: "Set a session title"},
		{ID: pinID, Title: pinTitle, Desc: pinDesc},
		{ID: "delete", Title: "Delete", Desc: "Permanently delete this session"},
	})
}

func (a *App) openSessionRename(id string) {
	if a.busyReject("rename session") {
		return
	}
	s := a.sessionByID(id)
	if s == nil {
		return
	}
	a.sessionAction = id
	a.openInput(inputSessionRename, "Session title", false)
	a.secretEd.SetText(sessionTitle(s))
}

func (a *App) openSessionDelete(id string) {
	if a.busyReject("delete session") {
		return
	}
	s := a.sessionByID(id)
	if s == nil {
		return
	}
	a.sessionAction = id
	a.sessionConfirm = sessionTitle(s)
	a.openInput(inputSessionDelete, `Type "`+a.sessionConfirm+`" to delete`, false)
}

func (a *App) renameSession(id, title string) {
	if a.busyReject("rename session") {
		return
	}
	title = strings.TrimSpace(title)
	if title == "" {
		a.announceError("Session title is required")
		return
	}
	a.closeOverlay()
	rt := a.rt
	current := a.sess
	a.worker(func(ctx context.Context) {
		var err error
		if current != nil && current.ID == id {
			err = rt.Sessions.Save(ctx, current)
		}
		if err == nil {
			err = rt.RenameSession(ctx, id, title)
		}
		var fresh *session.Session
		var list []*session.Session
		if err == nil {
			fresh, err = rt.LoadSession(ctx, id)
		}
		if err == nil {
			list, err = rt.ListSessions(ctx, 0)
		}
		a.post(func() {
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.refreshActiveSession(fresh)
			a.applySessionList(list)
			a.announceSuccess("Renamed session to " + title)
		})
	})
}

func (a *App) setSessionPinned(id string, pinned bool) {
	action := "pin session"
	if !pinned {
		action = "unpin session"
	}
	if a.busyReject(action) {
		return
	}
	a.closeOverlay()
	rt := a.rt
	current := a.sess
	a.worker(func(ctx context.Context) {
		var err error
		if current != nil && current.ID == id {
			err = rt.Sessions.Save(ctx, current)
		}
		if err == nil {
			err = rt.SetSessionPinned(ctx, id, pinned)
		}
		var fresh *session.Session
		var list []*session.Session
		if err == nil {
			fresh, err = rt.LoadSession(ctx, id)
		}
		if err == nil {
			list, err = rt.ListSessions(ctx, 0)
		}
		a.post(func() {
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.refreshActiveSession(fresh)
			a.applySessionList(list)
			a.announceSuccess(action + " complete")
		})
	})
}

func (a *App) submitSessionDelete(value string) {
	if a.busyReject("delete session") {
		return
	}
	if strings.TrimSpace(value) != a.sessionConfirm {
		a.announceWarning("Session name did not match; deletion cancelled")
		a.closeOverlay()
		return
	}
	id := a.sessionAction
	name := a.sessionConfirm
	active := a.sess != nil && a.sess.ID == id
	a.closeOverlay()
	if active {
		// The confirmed deletion owns this composer until the result arrives.
		a.busy, a.editor.ReadOnly, a.status = true, true, "deleting session"
	}
	rt, agentName := a.rt, a.agent
	a.worker(func(ctx context.Context) {
		err := rt.DeleteSession(ctx, id)
		deleted := err == nil
		var list []*session.Session
		var replacement *session.Session
		if err == nil {
			list, err = rt.ListSessions(ctx, 0)
		}
		if err == nil && active {
			if len(list) > 0 {
				replacement, err = rt.LoadSession(ctx, list[0].ID)
			} else {
				replacement, err = rt.NewSession(ctx, agentName)
				if err == nil {
					list, err = rt.ListSessions(ctx, 0)
				}
			}
		}
		a.post(func() {
			if active {
				a.busy, a.editor.ReadOnly, a.status = false, false, "ready"
			}
			if deleted && a.rt == rt {
				delete(a.attention.rows, id)
				for owner := range a.drafts {
					if owner.id == id {
						delete(a.drafts, owner)
					}
				}
				if a.queued != nil && a.queued.owner.sess.ID == id {
					a.queued = nil
				}
				if a.SessionID() == id {
					a.clearFeedback()
					a.setDraft(composerDraft{})
				}
			}
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.applySessionList(list)
			if replacement != nil {
				a.switchSession(replacement)
			}
			a.announceSuccess("Deleted session " + name)
		})
	})
}
