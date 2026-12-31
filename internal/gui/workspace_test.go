package gui

import (
	"errors"
	"path/filepath"
	"testing"

	"forge/internal/config"
	"forge/internal/help"
	forgeruntime "forge/internal/runtime"
)

func TestWorkspaceTimingDisplay(t *testing.T) {
	const display = "Worker timings (microseconds)\nContext  0\nFirst token  unknown\nGeneration  unknown\nSandbox  unknown\nClient  4" +
		"\nQueue wait  0\nIndependent verification  unknown\n\nAttempt 1 (initial)\nInput tokens  20\nCached input tokens  0\nOutput tokens  8\nPeak memory (bytes)  unknown"
	topic := help.Topic{ID: "codevium", Title: "Awaiting verification", Body: "Proposal pending"}
	got := workspaceResult(topic, nil, display)
	if got.Title != topic.Title || got.Body != topic.Body+"\n\n"+display {
		t.Fatal("proposal details or timings lost")
	}
	got = workspaceResult(topic, errors.New("publication unresolved"), display)
	if got.Title != "Check Codevium status before retry" || got.Body != "publication unresolved\n\n"+display {
		t.Fatal("unresolved status or timings lost")
	}
	if workspaceResult(topic, nil, "").Body != topic.Body {
		t.Fatal("invented timings outside submission")
	}
}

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
