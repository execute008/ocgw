package pty

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
)

// Streamer manages a per-session PTY reader goroutine that reads raw bytes
// from the tmux pane's PTY device and fans them out to all subscribers.
// It implements the non-blocking fan-out pattern from coder/websocket's
// chat example: slow subscribers are evicted rather than blocking the reader.
type Streamer struct {
	mu          sync.RWMutex
	subscribers map[string]*Subscriber
	cancel      context.CancelFunc // nil until Start() is called
	running     bool
	sessionID   string
}

// NewStreamer creates a Streamer for the given session ID.
// Call Start() to begin reading from the PTY device.
func NewStreamer(sessionID string) *Streamer {
	return &Streamer{
		subscribers: make(map[string]*Subscriber),
		sessionID:   sessionID,
	}
}

// Subscribe adds a subscriber to receive PTY output.
// Thread-safe — can be called while the reader is active.
func (s *Streamer) Subscribe(sub *Subscriber) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscribers[sub.id] = sub
}

// Unsubscribe removes a subscriber by ID.
// Thread-safe — can be called while the reader is active.
func (s *Streamer) Unsubscribe(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subscribers, id)
}

// SubscriberCount returns the current number of subscribers.
func (s *Streamer) SubscriberCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subscribers)
}

// Start opens the PTY device at ptsPath and begins reading in a goroutine.
// Returns an error if the file cannot be opened or the streamer is already running.
func (s *Streamer) Start(ptsPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return ErrAlreadyRunning
	}

	f, err := os.Open(ptsPath)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.running = true

	go s.readLoop(ctx, f)

	return nil
}

// Stop cancels the PTY reader goroutine. The readLoop will close the file.
func (s *Streamer) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.running = false
}

// IsRunning returns whether the PTY reader goroutine is active.
func (s *Streamer) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// readLoop reads from the PTY file in a loop and broadcasts each chunk
// to all subscribers. It closes the file on exit (context cancellation,
// EOF, or read error).
func (s *Streamer) readLoop(ctx context.Context, f *os.File) {
	defer f.Close()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	buf := make([]byte, 4096)
	for {
		// Check for cancellation before blocking on Read.
		select {
		case <-ctx.Done():
			slog.Info("PTY reader stopped", "session", s.sessionID, "reason", "context cancelled")
			return
		default:
		}

		n, err := f.Read(buf)
		if n > 0 {
			// CRITICAL: Must copy because buf is reused on the next iteration.
			// Sending buf[:n] directly would be a data race (Pitfall 3).
			data := make([]byte, n)
			copy(data, buf[:n])
			s.broadcast(data)
		}
		if err != nil {
			// Distinguish clean shutdown from unexpected errors.
			if ctx.Err() != nil {
				slog.Info("PTY reader stopped", "session", s.sessionID, "reason", "context cancelled")
			} else if err == io.EOF {
				slog.Info("PTY reader EOF", "session", s.sessionID)
			} else {
				// EIO or other error — PTY master may have closed (session exit).
				slog.Warn("PTY read error", "session", s.sessionID, "error", err)
			}
			return
		}
	}
}

// broadcast sends data to all subscribers using non-blocking sends.
// If a subscriber's channel is full, closeSlow is called in a goroutine
// to evict it without blocking the PTY reader (Pitfall 2 prevention).
func (s *Streamer) broadcast(data []byte) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, sub := range s.subscribers {
		select {
		case sub.msgs <- data:
		default:
			go sub.closeSlow()
		}
	}
}

// ErrAlreadyRunning is returned by Start when the streamer is already active.
var ErrAlreadyRunning = errAlreadyRunning{}

type errAlreadyRunning struct{}

func (errAlreadyRunning) Error() string { return "streamer is already running" }
