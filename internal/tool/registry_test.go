package tool

import "testing"

func TestMatchAndResolve(t *testing.T) {
	r := NewRegistry()
	r.Register(&Fake{ToolName: "files.read"})
	r.Register(&Fake{ToolName: "files.write"})
	r.Register(&Fake{ToolName: "shell.exec"})
	got := r.Resolve([]string{"files.*", "shell.exec"})
	if len(got) != 3 {
		t.Fatalf("got %d tools", len(got))
	}
	if got[0].Name() != "files.read" || got[1].Name() != "files.write" || got[2].Name() != "shell.exec" {
		t.Fatalf("unstable order: %s, %s, %s", got[0].Name(), got[1].Name(), got[2].Name())
	}
	if !Match("files.*", "files.read") || Match("files.*", "shell.exec") {
		t.Fatal("wildcard mismatch")
	}
}

func TestResolvePreservesPatternPriorityAndSortsMatches(t *testing.T) {
	r := NewRegistry()
	for _, name := range []string{"code.symbol", "files.write", "code.map", "files.read"} {
		r.Register(&Fake{ToolName: name})
	}
	got := r.Resolve([]string{"files.*", "code.*"})
	want := []string{"files.read", "files.write", "code.map", "code.symbol"}
	for i, expected := range want {
		if got[i].Name() != expected {
			t.Fatalf("tool %d = %q, want %q", i, got[i].Name(), expected)
		}
	}
}

func TestEffectsAreExplicitAndDefaultConservatively(t *testing.T) {
	r := NewRegistry()
	r.RegisterEffect(&Fake{ToolName: "files.read"}, EffectReadOnly)
	r.Register(&Fake{ToolName: "custom.unknown"})

	readEffect, err := r.Effect("files.read")
	if err != nil || readEffect != EffectReadOnly {
		t.Fatalf("read effect=%q err=%v", readEffect, err)
	}
	defaultEffect, err := r.Effect("custom.unknown")
	if err != nil || defaultEffect != EffectMutation {
		t.Fatalf("default effect=%q err=%v", defaultEffect, err)
	}
	if _, err := r.Effect("missing"); err == nil {
		t.Fatal("missing tool effect did not fail")
	}
}
