package gui

import (
	"context"
	"testing"
)

func TestIsExitCommand(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"/exit", true},
		{"  /quit  ", true},
		{"/exit now", true},
		{"/quit now", true},
		{"/cancel", false},
		{"exit", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isExitCommand(tt.input); got != tt.want {
			t.Errorf("isExitCommand(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestExitCommandBypassesBusyState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx, cancelAll: cancel, busy: true}
	a.editor.SetText("/exit")

	a.submitEditor()

	if !a.quitting.Load() {
		t.Fatal("exit command did not start shutdown")
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("exit command did not cancel the app context")
	}
}

func TestQuitIsIdempotent(t *testing.T) {
	ctx, cancelAll := context.WithCancel(context.Background())
	cancelled := 0
	a := &App{
		ctx:       ctx,
		cancelAll: cancelAll,
		cancel:    func() { cancelled++ },
	}

	a.quit()
	a.quit()

	if cancelled != 1 {
		t.Fatalf("active run cancelled %d times, want 1", cancelled)
	}
}
