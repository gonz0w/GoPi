package gui

import (
	"path/filepath"
	"testing"
)

func TestWorkspaceFormPrivateAndCancellable(t *testing.T) {
	a := &App{}
	if !a.command("/codevium") || a.overlay != overlayInput || a.commandBelongsInConversation("/codevium") {
		t.Fatal("expected private form")
	}
	for _, value := range []string{"/client", "/private/profile", "/private/work"} {
		a.secretEd.SetText(value)
		a.submitInput()
		if a.secretEd.Text() != "" {
			t.Fatal("input retained")
		}
	}
	a.closeOverlay()
	if a.selection != (workspaceForm{}) {
		t.Fatal("selection retained")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if outsideProject(root, root) || !outsideProject(root, filepath.Dir(root)) {
		t.Fatal("workspace isolation")
	}
}
