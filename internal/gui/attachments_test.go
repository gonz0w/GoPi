package gui

import (
	"strings"
	"testing"
)

func TestAttachmentPicker(t *testing.T) {
	a, ev := artifactFixture(t, "data.txt", []byte("fixture"))
	a.apply(ev)
	drainSessionWorkers(a)
	a.editor.SetText("Explain @")
	a.openAttachments(true)
	drainSessionWorkers(a)
	if len(a.pickItems) != 1 || a.pickItems[0].attachment.Kind != "artifact" {
		t.Fatal(a.pickItems)
	}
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
