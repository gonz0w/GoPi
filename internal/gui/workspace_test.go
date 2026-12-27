package gui

import (
	"forge/internal/config"
	forgeruntime "forge/internal/runtime"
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

func TestWorkspaceFormLengths(t *testing.T) {
	for _, command := range []string{"/codevium", "/codevium-submit", "/codevium-verify"} {
		a := &App{rt: &forgeruntime.Runtime{Cfg: &config.Config{}}}
		if !a.command(command) {
			t.Fatal(command)
		}
		n := len(workspacePrompts)
		if command == "/codevium-submit" {
			n += len(submitPrompts)
		}
		for i := 0; i < n; i++ {
			if a.overlay != overlayInput {
				t.Fatalf("form ended on field %d", i)
			}
			a.workspaceInput("relative")
		}
		if a.overlay != overlayNone || a.busy || a.selection != (workspaceForm{}) {
			t.Fatal("invalid selection dispatched or retained")
		}
	}
}
