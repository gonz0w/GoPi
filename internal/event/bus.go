package event

import (
	"sync"
	"sync/atomic"
)

type EventFilter struct {
	Types     []string
	RunID     string
	SessionID string
}

type Bus struct {
	mu        sync.RWMutex
	publishMu sync.Mutex
	subs      []*subscription
	seq       atomic.Int64
	dropped   atomic.Int64
}

type subscription struct {
	filter   EventFilter
	ch       chan Event
	reliable bool
	done     chan struct{}
	mu       sync.Mutex
	closed   bool
	inflight sync.WaitGroup
}

func NewBus() *Bus {
	return &Bus{}
}

func (b *Bus) Publish(e Event) {
	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	if e.Sequence == 0 {
		e.Sequence = b.seq.Add(1)
	}
	b.mu.RLock()
	subs := append([]*subscription(nil), b.subs...)
	b.mu.RUnlock()
	for _, s := range subs {
		if !match(s.filter, e) {
			continue
		}
		if s.publish(e) {
			b.dropped.Add(1)
		}
	}
}

func (b *Bus) Subscribe(filter EventFilter) (<-chan Event, func()) {
	return b.subscribe(filter, 256, false)
}

func (b *Bus) SubscribeReliable(filter EventFilter, buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 1024
	}
	return b.subscribe(filter, buffer, true)
}

func (b *Bus) Dropped() int64 { return b.dropped.Load() }

func (b *Bus) subscribe(filter EventFilter, buffer int, reliable bool) (<-chan Event, func()) {
	ch := make(chan Event, buffer)
	sub := &subscription{filter: filter, ch: ch, reliable: reliable, done: make(chan struct{})}
	b.mu.Lock()
	b.subs = append(b.subs, sub)
	b.mu.Unlock()
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			for i, s := range b.subs {
				if s.ch == ch {
					b.subs = append(b.subs[:i], b.subs[i+1:]...)
					s.close()
					return
				}
			}
		})
	}
	return ch, unsub
}

func (s *subscription) publish(e Event) (dropped bool) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.inflight.Add(1)
	s.mu.Unlock()
	defer s.inflight.Done()

	if s.reliable {
		select {
		case s.ch <- e:
		case <-s.done:
		}
		return false
	}
	select {
	case s.ch <- e:
	case <-s.done:
	default:
		return true
	}
	return false
}

func (s *subscription) close() {
	s.mu.Lock()
	s.closed = true
	close(s.done)
	s.mu.Unlock()
	s.inflight.Wait()
	close(s.ch)
}

func match(f EventFilter, e Event) bool {
	if f.RunID != "" && f.RunID != e.RunID {
		return false
	}
	if f.SessionID != "" && f.SessionID != e.SessionID && f.SessionID != e.ConversationSessionID {
		return false
	}
	if len(f.Types) == 0 {
		return true
	}
	for _, t := range f.Types {
		if t == e.Type {
			return true
		}
	}
	return false
}
