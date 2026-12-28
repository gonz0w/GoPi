package specloop

import (
	"context"
	"io/fs"
	"sync"

	"forge/internal/model"
	"forge/internal/planning"
)

// The coordinator owns this scope. Only references survive settlement.
type scopeKey struct{}
type executionScope struct {
	task     planning.Task
	fill     Fill
	mu       sync.Mutex
	snippets []planning.Evidence
}

func ExecutionTask(ctx context.Context) (planning.Task, bool) {
	s, ok := ctx.Value(scopeKey{}).(*executionScope)
	if !ok {
		return planning.Task{}, false
	}
	return s.task, true
}

func RecordSnippet(ctx context.Context, path, name string) {
	s, ok := ctx.Value(scopeKey{}).(*executionScope)
	if !ok || !fs.ValidPath(path) || len(path) > 512 || name == "" || len(name) > 256 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.snippets {
		if e.URI == path && e.Content == name {
			return
		}
	}
	if len(s.snippets) < 64 {
		s.snippets = append(s.snippets, planning.Evidence{Kind: "snippet", URI: path, Content: name})
	}
}

// Fill belongs to one synchronous executor invocation and its optional repair.
// It never crosses a claim boundary or becomes workflow state.
type Fill struct {
	Failure          Location
	Prefix, Metadata string
	Recent           []model.Message
	Omitted          int
}

func ExecutionFill(ctx context.Context) *Fill {
	s, _ := ctx.Value(scopeKey{}).(*executionScope)
	if s == nil {
		return nil
	}
	return &s.fill
}

func SnippetRefs(ctx context.Context) []planning.Evidence {
	s, ok := ctx.Value(scopeKey{}).(*executionScope)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]planning.Evidence(nil), s.snippets...)
}
