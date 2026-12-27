package ferr

import (
	"fmt"
	"testing"
)

func TestLifecycle(t *testing.T) {
	err := Lifecycle("approval_required", "approval is required")
	if err.Kind != KindLifecycle {
		t.Fatalf("Kind = %q, want %q", err.Kind, KindLifecycle)
	}
	if err.Code != "approval_required" {
		t.Fatalf("Code = %q, want approval_required", err.Code)
	}
	if err.Message != "approval is required" {
		t.Fatalf("Message = %q, want approval is required", err.Message)
	}
	if err.ExitCode() != 6 {
		t.Fatalf("Error.ExitCode() = %d, want 6", err.ExitCode())
	}
	if got := ExitCode(fmt.Errorf("gate failed: %w", err)); got != 6 {
		t.Fatalf("ExitCode(wrapped lifecycle error) = %d, want 6", got)
	}
	if !IsKind(err, KindLifecycle) {
		t.Fatal("lifecycle error did not match KindLifecycle")
	}
}
