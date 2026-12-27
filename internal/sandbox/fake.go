package sandbox

import "context"

type Fake struct {
	BoxName      string
	Handler      func(ctx context.Context, spec ExecutionSpec) (ExecutionResult, error)
	StartHandler func(ctx context.Context, spec ExecutionSpec) (Process, error)
	Last         ExecutionSpec
}

func (f *Fake) Start(ctx context.Context, spec ExecutionSpec) (Process, error) {
	f.Last = spec
	if f.StartHandler != nil {
		return f.StartHandler(ctx, spec)
	}
	return nil, nil
}

func (f *Fake) Name() string {
	if f.BoxName != "" {
		return f.BoxName
	}
	return "fake"
}

func (f *Fake) Execute(ctx context.Context, spec ExecutionSpec) (ExecutionResult, error) {
	f.Last = spec
	if f.Handler != nil {
		return f.Handler(ctx, spec)
	}
	return ExecutionResult{}, nil
}
