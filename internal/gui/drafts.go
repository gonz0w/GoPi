package gui

import (
	"fmt"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"forge/internal/runtime"
	"forge/internal/session"
	"gioui.org/widget"
)

const (
	maxSessionDrafts = 8
	maxWindowDrafts  = 32
	maxDraftBytes    = 16 << 10
)

// Drafts belong to this window. A reloaded session keeps its drafts, but a
// different session that reuses the same short ID cannot take them.
type draftOwner struct {
	id      string
	created time.Time
}

func ownerOf(s *session.Session) draftOwner {
	if s == nil {
		return draftOwner{}
	}
	return draftOwner{s.ID, s.CreatedAt.UTC()}
}

type composerDraft struct {
	text string
	refs []runtime.Attachment
}

func (a *App) currentDraft() composerDraft {
	return composerDraft{a.editor.Text(), slices.Clone(a.refs)}
}

func (d composerDraft) empty() bool { return d.text == "" && len(d.refs) == 0 }

// Check before creating a new session and again when its callback runs.
func (a *App) canLeaveDraft() bool {
	if a.feedback != nil {
		a.announceWarning("Finish or remove review feedback before switching sessions.")
		return false
	}
	if a.editor.Text() == "" && len(a.refs) == 0 {
		return true
	}
	if len(a.editor.Text()) > maxDraftBytes {
		a.announceWarning("Shorten the draft to 16 KiB or clear it before switching sessions.")
		return false
	}
	return a.hasDraftSpace()
}

func (a *App) hasDraftSpace() bool {
	total := 0
	for _, drafts := range a.drafts {
		total += len(drafts)
	}
	if len(a.drafts[ownerOf(a.sess)]) >= maxSessionDrafts || total >= maxWindowDrafts {
		a.announceWarning("Draft limit reached. Discard a draft or clear the composer first.")
		return false
	}
	return true
}

func (a *App) setDraft(d composerDraft) {
	// Reset undo history too. It must not resurrect text from another session.
	a.editor = widget.Editor{Submit: true}
	a.editor.SetText(d.text)
	end := utf8.RuneCountInString(d.text)
	a.editor.SetCaret(end, end)
	a.refs = d.refs
	a.histIdx, a.histDraft = -1, ""
	a.slashText, a.slashDismissed = d.text, true
	a.requestFocus(focusComposer)
}

func (a *App) keepDrafts(owner draftOwner, drafts []composerDraft) {
	if len(drafts) == 0 {
		delete(a.drafts, owner)
		return
	}
	if a.drafts == nil {
		a.drafts = make(map[draftOwner][]composerDraft)
	}
	a.drafts[owner] = drafts
}

// A restore swaps with the live composer, even at capacity.
func (a *App) changeDraft(action string, index int) bool {
	owner := ownerOf(a.sess)
	list := a.drafts[owner]
	if owner.id == "" || a.feedback != nil || (action != "stash" && (index < 0 || index >= len(list))) {
		return false
	}
	if action == "stash" || action == "restore" {
		current := a.currentDraft()
		if len(current.text) > maxDraftBytes {
			a.announceWarning("Draft exceeds 16 KiB. Shorten it before saving or swapping.")
			return false
		}
		if action == "stash" {
			if current.empty() || !a.hasDraftSpace() {
				return false
			}
			list = append(list, current)
			a.setDraft(composerDraft{})
		} else {
			selected := list[index]
			if current.empty() {
				list = slices.Delete(list, index, index+1)
			} else {
				list[index] = current
			}
			a.setDraft(selected)
		}
	} else {
		switch action {
		case "discard":
			list = slices.Delete(list, index, index+1)
		case "up":
			if index == 0 {
				return false
			}
			list[index], list[index-1] = list[index-1], list[index]
		case "down":
			if index+1 >= len(list) {
				return false
			}
			list[index], list[index+1] = list[index+1], list[index]
		default:
			return false
		}
	}
	a.keepDrafts(owner, list)
	return true
}

func (a *App) openDrafts() {
	if a.SessionID() == "" || a.feedback != nil || (a.busy && a.turn == nil) {
		a.announceWarning("Finish the current action before changing drafts.")
		return
	}
	list := a.drafts[ownerOf(a.sess)]
	var items []pickItem
	if a.editor.Text() != "" || len(a.refs) > 0 {
		items = append(items, pickItem{ID: "stash", Title: "Stash current draft", Desc: "Keep text and references in this window"})
	}
	for i, d := range list {
		title := inspectorText(d.text)
		if title == "" {
			title = "Attachments"
		}
		items = append(items, pickItem{ID: strconv.Itoa(i), Title: fmt.Sprintf("%d · %s", i+1, title), Desc: fmt.Sprintf("%d B · %d references", len(d.text), len(d.refs))})
	}
	if len(items) == 0 {
		a.announceInfo("No drafts. Type a message first.")
		return
	}
	a.openPick(pickDraft, fmt.Sprintf("Session drafts · %d of %d", len(list), maxSessionDrafts), items)
}

func (a *App) pickDraftItem(it pickItem) {
	if a.pickKind == pickDraft && it.ID != "stash" {
		index, err := strconv.Atoi(it.ID)
		list := a.drafts[ownerOf(a.sess)]
		if err != nil || index < 0 || index >= len(list) {
			return
		}
		a.draftIndex = index
		actions := []pickItem{{ID: "restore", Title: "Restore and edit", Desc: "Swap with any unfinished draft"}}
		if index > 0 {
			actions = append(actions, pickItem{ID: "up", Title: "Move up"})
		}
		if index+1 < len(list) {
			actions = append(actions, pickItem{ID: "down", Title: "Move down"})
		}
		actions = append(actions, pickItem{ID: "discard", Title: "Discard draft"})
		a.openPick(pickDraftAction, it.Title, actions)
		return
	}
	a.closeOverlay()
	if !a.changeDraft(it.ID, a.draftIndex) {
		return
	}
	if it.ID == "up" || it.ID == "down" {
		a.openDrafts()
		index := a.draftIndex
		if it.ID == "up" {
			index--
		} else {
			index++
		}
		for i, item := range a.pickItems {
			if item.ID == strconv.Itoa(index) {
				a.pickIdx = i
				break
			}
		}
		a.scrollPickIntoView()
	}
}
