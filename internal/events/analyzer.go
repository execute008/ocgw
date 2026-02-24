package events

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/execute008/ocgw/internal/session"
)

// SessionLister provides the list of active sessions.
// Matches session.Registry.List() signature.
type SessionLister interface {
	List() []*session.Session
}

// StatusDetectorFunc detects the current status of a session by ID.
// Matches the detectStatus closure signature used in main.go.
type StatusDetectorFunc func(ctx context.Context, sessionID string) session.Status

// Analyzer periodically polls session statuses and publishes events
// to the bus when transitions are detected.
type Analyzer struct {
	registry     SessionLister
	detectStatus StatusDetectorFunc
	bus          *Bus
	interval     time.Duration

	mu         sync.Mutex
	lastStatus map[string]session.Status

	cancel context.CancelFunc
	done   chan struct{}
}

// NewAnalyzer creates an Analyzer that polls at the given interval.
func NewAnalyzer(registry SessionLister, detectStatus StatusDetectorFunc, bus *Bus, interval time.Duration) *Analyzer {
	return &Analyzer{
		registry:     registry,
		detectStatus: detectStatus,
		bus:          bus,
		interval:     interval,
		lastStatus:   make(map[string]session.Status),
	}
}

// Start launches the polling goroutine. The goroutine stops when ctx
// is cancelled or Stop() is called.
func (a *Analyzer) Start(ctx context.Context) {
	ctx, a.cancel = context.WithCancel(ctx)
	a.done = make(chan struct{})

	go func() {
		defer close(a.done)
		ticker := time.NewTicker(a.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.poll(ctx)
			}
		}
	}()

	slog.Info("event analyzer started", "interval", a.interval)
}

// Stop cancels the polling goroutine and waits for it to finish.
func (a *Analyzer) Stop() {
	if a.cancel != nil {
		a.cancel()
	}
	if a.done != nil {
		<-a.done
	}
	slog.Info("event analyzer stopped")
}

// poll checks all sessions for status transitions and publishes events.
func (a *Analyzer) poll(ctx context.Context) {
	sessions := a.registry.List()

	// Build set of current session IDs for stale-entry cleanup.
	activeIDs := make(map[string]struct{}, len(sessions))

	a.mu.Lock()
	defer a.mu.Unlock()

	for _, sess := range sessions {
		activeIDs[sess.ID] = struct{}{}

		current := a.detectStatus(ctx, sess.ID)
		previous, known := a.lastStatus[sess.ID]

		if !known {
			// First time seeing this session — record status, no event.
			a.lastStatus[sess.ID] = current
			continue
		}

		if current == previous {
			continue
		}

		// Status changed — determine event type.
		eventType := classifyTransition(previous, current)

		event := SessionEvent{
			Event:          eventType,
			SessionID:      sess.ID,
			Timestamp:      time.Now(),
			PreviousStatus: string(previous),
			CurrentStatus:  string(current),
		}

		a.bus.Publish(event)
		slog.Info("session status transition",
			"session", sess.ID,
			"from", previous,
			"to", current,
			"event", eventType,
		)

		a.lastStatus[sess.ID] = current
	}

	// Clean up stale entries for sessions no longer in the registry.
	for id := range a.lastStatus {
		if _, active := activeIDs[id]; !active {
			delete(a.lastStatus, id)
		}
	}
}

// classifyTransition maps a status transition to the appropriate event type.
func classifyTransition(previous, current session.Status) EventType {
	switch {
	case current == session.StatusNeedsInput:
		return EventSessionNeedsInput
	case current == session.StatusExited:
		return EventSessionExited
	case previous == session.StatusRunning && current == session.StatusIdle:
		return EventSessionCompleted
	default:
		return EventSessionStatusChanged
	}
}
