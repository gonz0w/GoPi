package model

import (
	"context"
	"sync"
)

type Fake struct {
	Name    string
	Turns   [][]ModelEvent
	Handler func(Request) []ModelEvent
	mu      sync.Mutex
	i       int
	Last    Request
}

func (f *Fake) ID() string {
	if f.Name != "" {
		return f.Name
	}
	return "fake"
}

func (f *Fake) Stream(ctx context.Context, request Request) (<-chan ModelEvent, error) {
	f.mu.Lock()
	f.Last = request
	var events []ModelEvent
	switch {
	case f.Handler != nil:
		events = f.Handler(request)
	case f.i < len(f.Turns):
		events = f.Turns[f.i]
		f.i++
	}
	f.mu.Unlock()

	ch := make(chan ModelEvent, len(events)+1)
	go func() {
		defer close(ch)
		for _, e := range events {
			select {
			case <-ctx.Done():
				return
			case ch <- e:
			}
		}
	}()
	return ch, nil
}
