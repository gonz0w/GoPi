package gui

import (
	"strings"
	"testing"

	"forge/internal/agent"
	"forge/internal/model"
	"gioui.org/io/key"
)

func TestAttachmentPicker(t *testing.T) {
	a, ev := artifactFixture(t, "data.txt", []byte("fixture"))
	a.apply(ev)
	drainSessionWorkers(a)
	a.editor.SetText("Explain @")
	a.openAttachments(true)
	drainSessionWorkers(a)
	if len(a.pickItems) != 3 || a.pickItems[2].attachment.Kind != "artifact" {
		t.Fatal(a.pickItems)
	}
	a.pickIdx = 2
	a.activatePick()
	drainSessionWorkers(a)
	if a.editor.Text() != "Explain " || len(a.refs) != 1 || attachmentBytes(a.refs) != 7 {
		t.Fatal(a.editor.Text(), a.refs)
	}
	a.openAttachments(false)
	if !strings.Contains(a.pickItems[0].Title, "Remove") {
		t.Fatal(a.pickItems)
	}
	a.activatePick()
	drainSessionWorkers(a)
	if len(a.refs) != 0 || a.overlay != overlayNone {
		t.Fatal("remove")
	}
	a.openAttachments(false)
	a.pickFilter = "data.txt"
	a.searchAttachments()
	a.closeOverlay()
	drainSessionWorkers(a)
	if a.overlay != overlayNone || len(a.refs) > 0 {
		t.Fatal("late results")
	}
}

type excerptModel struct{ *model.Fake }

func (m excerptModel) LocalContextModel() model.Model { return m }

func TestPrivateExcerptPicker(t *testing.T) {
	a, _ := artifactFixture(t, "test.txt", nil)
	a.rt.Agents.Register(agent.Agent{Name: "reader", Model: "local", Policy: "reader"})
	a.rt.Models = model.NewRegistry()
	a.rt.Models.Register("local", excerptModel{&model.Fake{}})
	s, err := a.rt.NewSession(t.Context(), "reader")
	if err != nil {
		t.Fatal(err)
	}
	s.Add(model.Message{Role: "assistant", Content: "hidden first\nsecond line"})
	if err := a.rt.Sessions.Save(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	a.sess = s
	a.editor.SetText("Explain this")
	for _, tc := range []struct{ id, raw, want string }{
		{"quote", ". 1 2 2", "second line"},
		{"paste", "hidden note\nerror: broken\nerror: broken", "2x error: broken"},
	} {
		a.openAttachments(false)
		drainSessionWorkers(a)
		found := false
		for i, it := range a.pickItems {
			if strings.Contains(it.Title+it.Desc, "hidden") {
				t.Fatal("history in search results")
			}
			if it.ID == tc.id {
				a.pickIdx = i
				found = true
			}
		}
		if !found {
			t.Fatal("missing picker action")
		}
		a.activatePick()
		if a.overlay != overlayInput || tc.id == "paste" && a.secretEd.SingleLine {
			t.Fatal("wrong input mode")
		}
		a.secretEd.SetText(tc.raw)
		a.submitInput()
		drainSessionWorkers(a)
		if a.overlay != overlayHelp || !strings.HasSuffix(a.helpTopic.Body, tc.want) || strings.Contains(a.helpTopic.Body, "hidden") || a.secretEd.Text() != "" || a.editor.Text() != "Explain this" || len(s.Messages) != 1 {
			t.Fatalf("failed preview %s %s", tc.id, a.notice.Text)
		}
		a.onKey(key.Event{Name: key.NameEscape, State: key.Press})
		if a.helpTopic.Body != "" || a.overlay != overlayNone || a.focusOwner != focusComposer {
			t.Fatal("retained preview")
		}
	}
	if len(a.refs) != 2 {
		t.Fatal("lost attachment")
	}
}
