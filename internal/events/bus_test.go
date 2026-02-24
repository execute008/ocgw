package events

import (
	"sync"
	"testing"
	"time"
)

func TestSubscribeAndReceive(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	ch := bus.Subscribe("sub-1")

	event := SessionEvent{
		Event:     EventSessionCreated,
		SessionID: "s-abc123",
		Timestamp: time.Now(),
	}
	bus.Publish(event)

	select {
	case got := <-ch:
		if got.Event != EventSessionCreated {
			t.Errorf("event type = %q, want %q", got.Event, EventSessionCreated)
		}
		if got.SessionID != "s-abc123" {
			t.Errorf("session ID = %q, want %q", got.SessionID, "s-abc123")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

func TestMultipleSubscribers(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	ch1 := bus.Subscribe("sub-1")
	ch2 := bus.Subscribe("sub-2")
	ch3 := bus.Subscribe("sub-3")

	event := SessionEvent{
		Event:     EventSessionExited,
		SessionID: "s-multi",
		Timestamp: time.Now(),
	}
	bus.Publish(event)

	channels := []<-chan SessionEvent{ch1, ch2, ch3}
	for i, ch := range channels {
		select {
		case got := <-ch:
			if got.SessionID != "s-multi" {
				t.Errorf("subscriber %d: session ID = %q, want %q", i, got.SessionID, "s-multi")
			}
		case <-time.After(time.Second):
			t.Fatalf("subscriber %d: timeout waiting for event", i)
		}
	}
}

func TestUnsubscribe(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	ch := bus.Subscribe("sub-1")
	bus.Unsubscribe("sub-1")

	// Channel should be closed after unsubscribe.
	_, ok := <-ch
	if ok {
		t.Error("channel should be closed after unsubscribe")
	}

	// Publishing after unsubscribe should not panic.
	bus.Publish(SessionEvent{Event: EventSessionCreated, SessionID: "s-test"})
}

func TestUnsubscribeNonExistent(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	// Should not panic.
	bus.Unsubscribe("nonexistent")
}

func TestNonBlockingPublish(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	ch := bus.Subscribe("sub-1")

	// Fill the channel buffer (capacity 64).
	for i := 0; i < 64; i++ {
		bus.Publish(SessionEvent{Event: EventSessionCreated, SessionID: "s-fill"})
	}

	// Verify buffer is full by checking we got 64 events.
	for i := 0; i < 64; i++ {
		select {
		case <-ch:
		default:
			t.Fatalf("expected 64 events in buffer, only got %d", i)
		}
	}

	// Re-fill the buffer without draining.
	for i := 0; i < 64; i++ {
		bus.Publish(SessionEvent{Event: EventSessionCreated, SessionID: "s-fill"})
	}

	// This publish should NOT block even though the buffer is full.
	done := make(chan struct{})
	go func() {
		bus.Publish(SessionEvent{Event: EventSessionExited, SessionID: "s-overflow"})
		close(done)
	}()

	select {
	case <-done:
		// Publish returned without blocking — success.
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on full channel — non-blocking invariant violated")
	}
}

func TestClose(t *testing.T) {
	bus := NewBus()

	ch1 := bus.Subscribe("sub-1")
	ch2 := bus.Subscribe("sub-2")

	bus.Close()

	// Both channels should be closed.
	if _, ok := <-ch1; ok {
		t.Error("ch1 should be closed after bus.Close()")
	}
	if _, ok := <-ch2; ok {
		t.Error("ch2 should be closed after bus.Close()")
	}
}

func TestConcurrentSafety(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	var wg sync.WaitGroup

	// 10 goroutines subscribing/unsubscribing.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				subID := "sub-" + time.Now().String()
				bus.Subscribe(subID)
				bus.Unsubscribe(subID)
			}
		}(i)
	}

	// 10 goroutines publishing simultaneously.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				bus.Publish(SessionEvent{
					Event:     EventSessionCreated,
					SessionID: "s-concurrent",
					Timestamp: time.Now(),
				})
			}
		}()
	}

	wg.Wait()
}
