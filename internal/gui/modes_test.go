package gui

import (
	"forge/internal/agent"
	"forge/internal/model"
	"forge/internal/runtime"
	"forge/internal/session"
	"gioui.org/io/key"
	"strings"
	"testing"
)

func TestComposerModes(t *testing.T) {
	a, _ := sessionTestApp(t)
	a.agent = "default"
	a.sess = session.New("default", "old")
	a.rt.Agents.Register(agent.Agent{Name: "default", Model: "old"})
	a.rt.Models = model.NewRegistry()
	if label, cmd := a.profileCaption(); cmd != "/connect" || !strings.Contains(label, "Disconnected") {
		t.Fatal(label)
	}
	a.rt.Models.Register("new", &model.Fake{})
	a.editor.SetText("one\ntwo")
	a.command("/model")
	if a.pickKind != pickModel {
		t.Fatal("no model picker")
	}
	a.finishModel("new")
	if label, cmd := a.profileCaption(); cmd != "/model" || !strings.Contains(label, "new") {
		t.Fatal(label)
	}
	for _, mode := range []runtime.PromptMode{runtime.Ask, runtime.Plan, runtime.Execute} {
		a.onKey(key.Event{Name: "M", Modifiers: key.ModShortcut | key.ModShift})
		if a.promptMode != mode || a.editor.Text() != "one\ntwo" {
			t.Fatal(mode, a.promptMode, a.editor.Text())
		}
		if a.commandAllowed("/init") != (mode == runtime.Execute) || !a.commandAllowed("/help") {
			t.Fatal(mode)
		}
	}
	a.cycleMode()
	a.editor.SetText("/init")
	a.submitEditor()
	if a.editor.Text() != "/init" || a.command("/codevium-submit") {
		t.Fatal("restricted command dispatched")
	}
	a.editor.SetText("/mod")
	if s := a.slashSuggestions(); len(s) == 0 || s[0].Slash != "/model" {
		t.Fatal(s)
	}
	a.busy = true
	a.cycleMode()
	if a.promptMode != runtime.Ask {
		t.Fatal("changed while busy")
	}
}
