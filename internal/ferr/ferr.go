package ferr

import (
	"errors"
	"fmt"
)

type Kind string

const (
	KindProvider  Kind = "provider"
	KindTool      Kind = "tool"
	KindPolicy    Kind = "policy"
	KindSandbox   Kind = "sandbox"
	KindGraph     Kind = "graph"
	KindConfig    Kind = "config"
	KindLifecycle Kind = "lifecycle"
	KindContext   Kind = "context"
	KindRuntime   Kind = "runtime"
)

type Error struct {
	Kind      Kind
	Code      string
	Message   string
	Source    string
	Retryable bool
	Cause     error
	Meta      map[string]any
}

func (e *Error) Error() string {
	if e.Source != "" {
		return fmt.Sprintf("%s: %s: %s", e.Kind, e.Source, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

func (e *Error) ExitCode() int {
	switch e.Kind {
	case KindConfig:
		return 2
	case KindPolicy:
		return 3
	case KindProvider:
		return 4
	case KindGraph:
		return 5
	case KindLifecycle:
		return 6
	default:
		return 1
	}
}

func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

func Wrap(kind Kind, code, message string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

func Config(code, message string) *Error {
	return New(KindConfig, code, message)
}

func Provider(code, message string) *Error {
	return New(KindProvider, code, message)
}

func Tool(code, message string) *Error {
	return New(KindTool, code, message)
}

func Policy(code, message string) *Error {
	return New(KindPolicy, code, message)
}

func Sandbox(code, message string) *Error {
	return New(KindSandbox, code, message)
}

func Graph(code, message string) *Error {
	return New(KindGraph, code, message)
}

// Lifecycle creates an error raised by a lifecycle gate or transition.
func Lifecycle(code, message string) *Error {
	return New(KindLifecycle, code, message)
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var fe *Error
	if errors.As(err, &fe) {
		return fe.ExitCode()
	}
	return 1
}

func IsRetryable(err error) bool {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Retryable
	}
	return false
}

func IsKind(err error, kind Kind) bool {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Kind == kind
	}
	return false
}
