package pty

// Subscriber represents a single consumer of PTY output data.
// Each subscriber has a buffered channel that the Streamer broadcasts to,
// and a closeSlow callback invoked when the subscriber can't keep up.
type Subscriber struct {
	msgs      chan []byte
	closeSlow func()
	id        string
}

// NewSubscriber creates a Subscriber with the given connection identifier
// and slow-close callback. The message channel is buffered to 256 slots
// (256 × ~4KB = ~1MB max buffer per client, per RESEARCH.md recommendation).
func NewSubscriber(id string, closeSlow func()) *Subscriber {
	return &Subscriber{
		msgs:      make(chan []byte, 256),
		closeSlow: closeSlow,
		id:        id,
	}
}

// C returns a read-only channel for draining PTY output data.
// The WebSocket write loop should range over or select on this channel.
func (s *Subscriber) C() <-chan []byte {
	return s.msgs
}
