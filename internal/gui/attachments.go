package gui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"forge/internal/runtime"
)

type attachmentPicker struct {
	query   string
	mention bool
	cancel  context.CancelFunc
	epoch   int
}

func (p *attachmentPicker) stop() {
	p.epoch++
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

func attachmentBytes(refs []runtime.Attachment) int {
	n := 0
	for _, r := range refs {
		n += r.Bytes
	}
	return n
}

func (a *App) openAttachments(mention bool) {
	if a.busy || a.feedback != nil || a.SessionID() == "" {
		return
	}
	a.attach.mention = mention
	a.openPick(pickAttachment, "Attach context", nil)
	a.searchAttachments()
}

func attachmentItem(r runtime.Attachment) pickItem {
	desc := r.Kind
	if r.Kind == "symbol" {
		desc += fmt.Sprintf(" · %s:%d", r.Path, r.Line)
	}
	return pickItem{Title: r.Label, Desc: desc, attachment: &r}
}

func (a *App) searchAttachments() {
	p := &a.attach
	p.stop()
	q := a.pickFilter
	p.query = q
	a.pickItems = nil
	a.pickIdx = 0
	if q == "" {
		for i, r := range a.refs {
			it := attachmentItem(r)
			it.ID = strconv.Itoa(i)
			it.Title = "Remove · " + it.Title
			it.Desc += fmt.Sprintf(" · %d B", r.Bytes)
			a.pickItems = append(a.pickItems, it)
		}
	}
	if len(q) > 128 {
		a.pickTitle = "Search is limited to 128 bytes"
		return
	}
	var files []runtime.Artifact
	for i := len(a.blocks) - 1; i >= 0 && len(files) < 32; i-- {
		if c := a.blocks[i].artifact; c != nil && c.receipt.Kind == "file" {
			files = append(files, c.receipt)
		}
	}
	a.pickTitle = "Search graph or enter a file path"
	rt, viewer, epoch := a.rt, a.agent, p.epoch
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Second)
	p.cancel = cancel
	a.worker(func(context.Context) {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
		options := rt.ContextOptions(ctx, viewer, q, files)
		a.post(func() {
			if a.overlay != overlayPick || a.pickKind != pickAttachment || a.attach.epoch != epoch || a.pickFilter != q || a.rt != rt || a.agent != viewer {
				return
			}
			for _, r := range options {
				a.pickItems = append(a.pickItems, attachmentItem(r))
			}
			if len(a.pickItems) == 0 {
				a.pickTitle = "No matches · enter a workspace path"
			}
		})
	})
}

func (a *App) pickAttachment(it pickItem) {
	if a.busy || a.attach.query != a.pickFilter || it.attachment == nil {
		return
	}
	if it.ID != "" {
		i, err := strconv.Atoi(it.ID)
		if err == nil && i >= 0 && i < len(a.refs) {
			a.refs = slices.Delete(a.refs, i, i+1)
		}
		a.closeOverlay()
		return
	}
	if len(a.refs) >= 4 {
		a.announceWarning("Remove an attachment first.")
		return
	}
	ref := *it.attachment
	for _, r := range a.refs {
		if r.Kind == ref.Kind && r.Label == ref.Label && r.Path == ref.Path && r.Line == ref.Line {
			a.announceWarning("Already attached.")
			return
		}
	}
	a.attach.stop()
	epoch, viewer, rt := a.attach.epoch, a.agent, a.rt
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	a.attach.cancel = cancel
	a.worker(func(context.Context) {
		defer cancel()
		pinned, err := rt.PinAttachment(ctx, viewer, ref)
		a.post(func() {
			if a.overlay != overlayPick || a.pickKind != pickAttachment || a.attach.epoch != epoch || a.attach.query != a.pickFilter || a.agent != viewer || a.rt != rt || a.busy {
				return
			}
			if err != nil {
				a.pickTitle = err.Error()
				return
			}
			a.refs = append(a.refs, pinned)
			if a.attach.mention {
				draft := strings.TrimSuffix(a.editor.Text(), "@")
				a.editor.SetText(draft)
				end := utf8.RuneCountInString(draft)
				a.editor.SetCaret(end, end)
			}
			a.closeOverlay()
			a.announceInfo(fmt.Sprintf("Attached %s · %d B", inspectorText(pinned.Label), pinned.Bytes))
		})
	})
}

func (a *App) sendAttachments(text string) {
	if a.busyReject("attachments") {
		return
	}
	if text == "" || strings.HasPrefix(text, "/") {
		a.announceWarning("Enter a chat prompt or remove attachments before a command.")
		return
	}
	refs := slices.Clone(a.refs)
	rt, viewer, session := a.rt, a.agent, a.SessionID()
	ctx, cancel := context.WithCancel(a.ctx)
	a.busy, a.cancel, a.status = true, cancel, "checking attachments"
	a.worker(func(context.Context) {
		prepared, err := rt.WithAttachments(ctx, viewer, text, refs)
		a.post(func() {
			a.busy, a.cancelling, a.cancel, a.status = false, false, nil, "ready"
			if ctx.Err() != nil || a.rt != rt || a.agent != viewer || session != a.SessionID() || !slices.Equal(a.refs, refs) || strings.TrimSpace(a.editor.Text()) != text {
				cancel()
				a.announceWarning("Draft or session changed, or send cancelled. Check before sending.")
				return
			}
			if err != nil {
				cancel()
				a.announceWarning(err.Error())
				return
			}
			a.refs = nil
			a.recordInput(text)
			a.editor.SetText("")
			a.submitContext(prepared, cancel, text)
		})
	})
}
