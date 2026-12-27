// Package authz carries caller identity and operation-scoped approvals through
// a context without imposing an authentication mechanism.
package authz

import (
	"context"
	"crypto/subtle"
	"errors"
)

// Principal identifies the caller responsible for an operation.
type Principal struct {
	AgentID       string
	SessionID     string
	RunID         string
	Human         bool
	ApprovalToken string
}

var (
	// ErrPrincipalRequired indicates that a context has no principal.
	ErrPrincipalRequired = errors.New("authz: principal required")
	// ErrApprovalRequired indicates that an operation lacks a matching approval.
	ErrApprovalRequired = errors.New("authz: approval required")
)

type principalKey struct{}
type approvalKey string

// WithPrincipal returns a child context carrying principal.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// PrincipalFrom returns the principal carried by ctx, if any.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

// RequirePrincipal returns the principal carried by ctx or ErrPrincipalRequired.
func RequirePrincipal(ctx context.Context) (Principal, error) {
	principal, ok := PrincipalFrom(ctx)
	if !ok {
		return Principal{}, ErrPrincipalRequired
	}
	return principal, nil
}

// WithApproval returns a child context approving operation with the current
// principal's token. An empty operation or token does not grant approval.
func WithApproval(ctx context.Context, operation string) context.Context {
	principal, ok := PrincipalFrom(ctx)
	if !ok || operation == "" || principal.ApprovalToken == "" {
		return ctx
	}
	return context.WithValue(ctx, approvalKey(operation), principal.ApprovalToken)
}

// ApprovedFor reports whether the current principal has approval for operation.
func ApprovedFor(ctx context.Context, operation string) bool {
	if operation == "" {
		return false
	}
	principal, ok := PrincipalFrom(ctx)
	if !ok || principal.ApprovalToken == "" {
		return false
	}
	token, ok := ctx.Value(approvalKey(operation)).(string)
	return ok && len(token) == len(principal.ApprovalToken) &&
		subtle.ConstantTimeCompare([]byte(token), []byte(principal.ApprovalToken)) == 1
}

// RequireApproval returns ErrApprovalRequired unless operation is approved for
// the current principal.
func RequireApproval(ctx context.Context, operation string) error {
	if !ApprovedFor(ctx, operation) {
		return ErrApprovalRequired
	}
	return nil
}
