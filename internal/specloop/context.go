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
	attempt  string
	order    []string
	spans    map[string]SpanRef
	task     planning.Task
	fill     Fill
	mu       sync.Mutex
	snippets []planning.Evidence
}

// SpanRef is a lookup hint for a fitted card. Resolution must still check
// the active claim, path policy and exact source identity.
type SpanRef struct {
	Identity   [32]byte
	Path, Name string
	Line       int
}

func ExecutionAttempt(ctx context.Context) string {
	s, _ := ctx.Value(scopeKey{}).(*executionScope)
	if s == nil || ctx.Err() != nil {
		return ""
	}
	return s.attempt
}

func RecordSpan(ctx context.Context, id string, ref SpanRef) {
	s, _ := ctx.Value(scopeKey{}).(*executionScope)
	if s == nil || id == "" || s.attempt == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.spans == nil {
		s.spans = make(map[string]SpanRef)
	}
	if prior, ok := s.spans[id]; !ok {
		s.order = append(s.order, id)
	} else if prior != ref {
		// Keep a conflicting ID unusable for the rest of this attempt.
		ref = SpanRef{}
	}
	s.spans[id] = ref
}

func ExecutionSpan(ctx context.Context, id string) (SpanRef, bool) {
	s, _ := ctx.Value(scopeKey{}).(*executionScope)
	if s == nil || ctx.Err() != nil {
		return SpanRef{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := s.spans[id]
	return ref, ref.Line > 0
}

// SelectedSpans keeps fitted order and line identity separate from snippet evidence.
func SelectedSpans(ctx context.Context) []SpanRef {
	s, _ := ctx.Value(scopeKey{}).(*executionScope)
	if s == nil || ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var refs []SpanRef
	for _, id := range s.order {
		if ref := s.spans[id]; ref.Line > 0 {
			refs = append(refs, ref)
		}
	}
	return refs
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
