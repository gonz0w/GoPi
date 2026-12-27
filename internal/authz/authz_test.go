package authz

import (
	"context"
	"errors"
	"testing"
)

func TestPrincipalContext(t *testing.T) {
	ctx := context.Background()
	if _, ok := PrincipalFrom(ctx); ok {
		t.Fatal("unexpected principal")
	}
	if _, err := RequirePrincipal(ctx); !errors.Is(err, ErrPrincipalRequired) {
		t.Fatalf("RequirePrincipal error = %v, want %v", err, ErrPrincipalRequired)
	}

	want := Principal{
		AgentID:       "agent-1",
		SessionID:     "session-1",
		RunID:         "run-1",
		Human:         true,
		ApprovalToken: "secret",
	}
	child := WithPrincipal(ctx, want)
	got, err := RequirePrincipal(child)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("principal = %#v, want %#v", got, want)
	}
	if _, ok := PrincipalFrom(ctx); ok {
		t.Fatal("WithPrincipal modified parent context")
	}
}

func TestOperationScopedApproval(t *testing.T) {
	principal := Principal{AgentID: "agent-1", ApprovalToken: "secret"}
	ctx := WithPrincipal(context.Background(), principal)
	approved := WithApproval(ctx, "run.cancel")

	if !ApprovedFor(approved, "run.cancel") {
		t.Fatal("expected run.cancel approval")
	}
	if ApprovedFor(approved, "run.delete") {
		t.Fatal("approval escaped its operation scope")
	}
	if ApprovedFor(ctx, "run.cancel") {
		t.Fatal("WithApproval modified parent context")
	}
	if err := RequireApproval(approved, "run.cancel"); err != nil {
		t.Fatalf("RequireApproval error = %v", err)
	}
	if err := RequireApproval(approved, "run.delete"); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("RequireApproval error = %v, want %v", err, ErrApprovalRequired)
	}

	replaced := WithPrincipal(approved, Principal{AgentID: "agent-1", ApprovalToken: "different"})
	if ApprovedFor(replaced, "run.cancel") {
		t.Fatal("approval survived principal token replacement")
	}
}

func TestApprovalRequiresTokenAndOperation(t *testing.T) {
	ctx := WithPrincipal(context.Background(), Principal{AgentID: "agent-1"})
	if ApprovedFor(WithApproval(ctx, "run.cancel"), "run.cancel") {
		t.Fatal("empty token granted approval")
	}

	ctx = WithPrincipal(ctx, Principal{AgentID: "agent-1", ApprovalToken: "secret"})
	if ApprovedFor(WithApproval(ctx, ""), "") {
		t.Fatal("empty operation granted approval")
	}
}
