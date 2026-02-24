package events

import (
	"log/slog"
	"sync"
)

// Bus is an in-process pub/sub event bus for session events.
// Subscribers receive events on buffered channels. Publish is
// non-blocking: slow subscribers have events dropped rather than
// causing back-pressure (same pattern as PTY fan-out).
type Bus struct {
	mu          sync.RWMutex
	subscribers map[string]chan SessionEvent
}

// NewBus creates a new event bus with no subscribers.
func NewBus() *Bus {
	return &Bus{
		subscribers: make(map[string]chan SessionEvent),
	}
}

// Subscribe registers a new subscriber with the given ID and returns a
// receive-only channel of session events. The channel is buffered (capacity 64)
// to absorb short bursts without dropping events.
func (b *Bus) Subscribe(id string) <-chan SessionEvent {
	ch := make(chan SessionEvent, 64)
	b.mu.Lock()
	b.subscribers[id] = ch
	b.mu.Unlock()
	return ch
}

// Unsubscribe removes the subscriber with the given ID and closes its channel.
// No-op if the subscriber does not exist.
func (b *Bus) Unsubscribe(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch, ok := b.subscribers[id]; ok {
		delete(b.subscribers, id)
		close(ch)
	}
}

// Publish sends an event to all current subscribers. If a subscriber's
// channel is full, the event is dropped and a debug-level log is emitted.
// Publish never blocks.
func (b *Bus) Publish(event SessionEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for id, ch := range b.subscribers {
		select {
		case ch <- event:
		default:
			slog.Debug("event dropped for slow subscriber", "subscriber", id, "event", event.Event)
		}
	}
}

// Close unsubscribes all subscribers and closes their channels.
// Used during shutdown.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, ch := range b.subscribers {
		close(ch)
		delete(b.subscribers, id)
	}
}
