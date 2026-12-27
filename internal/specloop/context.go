package specloop

import (
	"context"
	"io/fs"
	"sync"

	"forge/internal/planning"
)

// The coordinator owns this scope. Only references survive settlement.
type scopeKey struct{}
type executionScope struct {
	task     planning.Task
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
