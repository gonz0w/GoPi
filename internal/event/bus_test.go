package event

import (
	"sync"
	"testing"
	"time"
)

func TestBusPublishSubscribe(t *testing.T) {
	b := NewBus()
	ch, unsub := b.Subscribe(EventFilter{Types: []string{AgentStarted}})
	defer unsub()
	b.Publish(New(AgentStarted, "agent/x", "r1", "s1", map[string]any{"ok": true}))
	b.Publish(New(AgentCompleted, "agent/x", "r1", "s1", nil))
	select {
	case ev := <-ch:
		if ev.Type != AgentStarted {
			t.Fatalf("got %s", ev.Type)
		}
		if ev.Sequence == 0 {
			t.Fatal("missing sequence")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
	select {
	case ev := <-ch:
		t.Fatalf("unexpected %s", ev.Type)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestSessionFilterIncludesProjectedConversationEvents(t *testing.T) {
	bus := NewBus()
	events, unsubscribe := bus.Subscribe(EventFilter{SessionID: "conversation"})
	defer unsubscribe()
	ev := ToConversation(New(AgentStarted, "agent/worker", "run", "child", nil), "conversation")
	bus.Publish(ev)
	select {
	case received := <-events:
		if received.SessionID != "child" || received.ConversationSessionID != "conversation" {
			t.Fatalf("projected event=%+v", received)
		}
	case <-time.After(time.Second):
		t.Fatal("projected conversation event was not delivered")
	}
}

func TestBusCountsBestEffortDrops(t *testing.T) {
	b := NewBus()
	_, unsub := b.Subscribe(EventFilter{})
	defer unsub()
	for i := 0; i < 300; i++ {
		b.Publish(New(AgentStarted, "agent/x", "r", "s", nil))
	}
	if b.Dropped() == 0 {
		t.Fatal("expected dropped event count")
	}
}

func TestReliableSubscriberAppliesBackpressureWithoutLoss(t *testing.T) {
	b := NewBus()
	ch, unsub := b.SubscribeReliable(EventFilter{}, 1)
	defer unsub()
	const count = 100
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < count; i++ {
			b.Publish(New(AgentStarted, "agent/x", "r", "s", nil))
		}
	}()
	for i := 0; i < count; i++ {
		<-ch
	}
	wg.Wait()
	if b.Dropped() != 0 {
		t.Fatalf("dropped=%d", b.Dropped())
	}
}

func TestConcurrentPublishDeliveryFollowsSequence(t *testing.T) {
	bus := NewBus()
	events, unsubscribe := bus.SubscribeReliable(EventFilter{}, 128)
	defer unsubscribe()
	const count = 100
	var publishers sync.WaitGroup
	for i := 0; i < count; i++ {
		publishers.Add(1)
		go func() {
			defer publishers.Done()
			bus.Publish(New(AgentStarted, "agent/worker", "run", "session", nil))
		}()
	}
	publishers.Wait()
	var previous int64
	for i := 0; i < count; i++ {
		ev := <-events
		if ev.Sequence <= previous {
			t.Fatalf("delivery sequence regressed: previous=%d current=%d", previous, ev.Sequence)
		}
		previous = ev.Sequence
	}
}

func TestUnsubscribeUnblocksReliablePublish(t *testing.T) {
	b := NewBus()
	ch, unsub := b.SubscribeReliable(EventFilter{}, 1)
	b.Publish(New(AgentStarted, "agent/x", "r", "s", nil))

	started := make(chan struct{})
	published := make(chan struct{})
	go func() {
		close(started)
		b.Publish(New(AgentCompleted, "agent/x", "r", "s", nil))
		close(published)
	}()
	<-started
	select {
	case <-published:
		t.Fatal("reliable publish did not apply backpressure")
	case <-time.After(50 * time.Millisecond):
	}

	unsubscribed := make(chan struct{})
	go func() {
		unsub()
		close(unsubscribed)
	}()
	select {
	case <-unsubscribed:
	case <-time.After(time.Second):
		t.Fatal("unsubscribe blocked behind reliable publish")
	}
	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("reliable publish remained blocked after unsubscribe")
	}

	if _, ok := <-ch; !ok {
		t.Fatal("buffered event was lost during unsubscribe")
	}
	if _, ok := <-ch; ok {
		t.Fatal("subscription channel was not closed")
	}
}
