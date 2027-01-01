package gui

import (
	hexencoding "encoding/hex"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

const snoozeDuration = 15 * time.Minute

func (v *attentionView) status(id string, now time.Time) (observation, time.Time) {
	var o observation
	var until time.Time
	if row := v.rows[id]; row != nil {
		o = row.shown
		if row.until.After(now) {
			until = row.until
		}
	}
	if v.offline {
		o = observation{state: disconnected, reason: "Local activity feed unavailable"}
	} else if o.state == "" {
		o.state, o.reason = unknown, "No recent run observation"
	}
	return o, until
}

func (o observation) label() string {
	if o.child != "" {
		return "Child · " + o.state
	}
	return o.state
}

func (a *App) activityLabel(gtx layout.Context, id string) string {
	o, until := a.attention.status(id, gtx.Now)
	if !until.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: until})
		return "Snoozed · " + o.label()
	}
	return o.label()
}

func (a *App) nextAttention(now time.Time) {
	sessions := a.visibleSessions()
	start := 0
	for i, s := range sessions {
		if s.ID == a.attention.cursor {
			start = i + 1
			break
		}
	}
	for i := range sessions {
		id := sessions[(start+i)%len(sessions)].ID
		o, until := a.attention.status(id, now)
		if until.IsZero() && o.priority() > 0 {
			a.openAttention(id, now)
			return
		}
	}
	a.announceInfo("No other visible sessions need attention.")
}

// Use a read-only snapshot, not a session switch or a child transcript.
func (a *App) openAttention(id string, now time.Time) {
	s := a.sessionByID(id)
	if s == nil {
		return
	}
	v := &a.attention
	if a.overlay != overlayPick || (a.pickKind != pickAttention && a.pickKind != pickSessionAction) {
		v.previous, v.focus = a.overlay, a.focusOwner
	}
	o, until := v.status(id, now)
	v.cursor, v.detail = id, o.id
	desc := o.reason
	if !o.at.IsZero() {
		desc = o.at.Local().Format("Jan 2 15:04:05") + " · " + desc
	}
	if len(o.run) == 8 {
		if _, err := hexencoding.DecodeString(o.run); err == nil {
			desc += " · Run " + o.run
		}
	}
	items := []pickItem{{ID: "back", Title: o.label(), Desc: desc}, {ID: "next", Title: "Next session needing attention"}}
	if !until.IsZero() {
		items = append(items, pickItem{ID: "wake", Title: "End snooze", Desc: "Snoozed until " + until.Local().Format("15:04")})
	} else if o.priority() > 0 {
		items = append(items, pickItem{ID: "snooze", Title: "Snooze for 15 minutes", Desc: "Only in this window. A new decision or failure wakes it."})
	}
	a.openPick(pickAttention, inspectorText(sessionTitle(s)), items)
	if o.state == unread {
		a.readCompletion(id)
	}
}

func (a *App) readCompletion(id string) {
	if row := a.attention.rows[id]; row != nil && row.root.state == unread {
		row.root.state = complete
		row.refresh()
	}
}

func (a *App) attentionAction(action string, now time.Time) {
	v := &a.attention
	if action == "next" {
		a.nextAttention(now)
		return
	}
	if row := v.rows[v.cursor]; row != nil && row.shown.id == v.detail {
		switch action {
		case "snooze":
			row.snoozed, row.until = now, now.Add(snoozeDuration)
		case "wake":
			row.until = time.Time{}
		}
	}
	a.closeOverlay()
	a.overlay = v.previous
	a.requestFocus(v.focus)
}
