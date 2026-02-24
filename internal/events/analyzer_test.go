package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/execute008/ocgw/internal/session"
)

// ---------------------------------------------------------------------------
// Mock types for analyzer tests
// ---------------------------------------------------------------------------

// mockSessionLister implements SessionLister for testing.
type mockSessionLister struct {
	mu       sync.Mutex
	sessions []*session.Session
}

func (m *mockSessionLister) List() []*session.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]*session.Session, len(m.sessions))
	copy(cp, m.sessions)
	return cp
}

func (m *mockSessionLister) setSessions(sessions []*session.Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions = sessions
}

// statusMap provides a thread-safe map of session ID → status for test control.
type statusMap struct {
	mu       sync.Mutex
	statuses map[string]session.Status
}

func newStatusMap() *statusMap {
	return &statusMap{statuses: make(map[string]session.Status)}
}

func (sm *statusMap) set(id string, s session.Status) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.statuses[id] = s
}

func (sm *statusMap) detector() StatusDetectorFunc {
	return func(_ context.Context, sessionID string) session.Status {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		if s, ok := sm.statuses[sessionID]; ok {
			return s
		}
		return session.StatusRunning
	}
}

// drainEvents reads events from a pre-subscribed channel with a timeout.
func drainEvents(ch <-chan SessionEvent, timeout time.Duration) []SessionEvent {
	var evts []SessionEvent
	deadline := time.After(timeout)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return evts
			}
			evts = append(evts, e)
		case <-deadline:
			return evts
		}
	}
}

// ---------------------------------------------------------------------------
// Analyzer transition tests
// ---------------------------------------------------------------------------

func TestAnalyzer_TransitionNeedsInput(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	sess := &session.Session{ID: "s-001", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	lister := &mockSessionLister{sessions: []*session.Session{sess}}
	sm := newStatusMap()
	sm.set("s-001", session.StatusRunning)

	// Subscribe BEFORE starting the analyzer to catch all events.
	ch := bus.Subscribe("test-collector")

	analyzer := NewAnalyzer(lister, sm.detector(), bus, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	analyzer.Start(ctx)

	// Wait for first poll to register the session (no event expected).
	time.Sleep(30 * time.Millisecond)

	// Transition running → needs_input.
	sm.set("s-001", session.StatusNeedsInput)

	evts := drainEvents(ch, 200*time.Millisecond)
	analyzer.Stop()

	found := false
	for _, e := range evts {
		if e.SessionID == "s-001" && e.Event == EventSessionNeedsInput {
			found = true
			if e.PreviousStatus != string(session.StatusRunning) {
				t.Errorf("previous status = %q, want %q", e.PreviousStatus, session.StatusRunning)
			}
			if e.CurrentStatus != string(session.StatusNeedsInput) {
				t.Errorf("current status = %q, want %q", e.CurrentStatus, session.StatusNeedsInput)
			}
			break
		}
	}
	if !found {
		t.Error("expected EventSessionNeedsInput, got none")
	}
}

func TestAnalyzer_TransitionExited(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	sess := &session.Session{ID: "s-002", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	lister := &mockSessionLister{sessions: []*session.Session{sess}}
	sm := newStatusMap()
	sm.set("s-002", session.StatusRunning)

	ch := bus.Subscribe("test-collector")

	analyzer := NewAnalyzer(lister, sm.detector(), bus, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	analyzer.Start(ctx)
	time.Sleep(30 * time.Millisecond)

	// Transition running → exited.
	sm.set("s-002", session.StatusExited)

	evts := drainEvents(ch, 200*time.Millisecond)
	analyzer.Stop()

	found := false
	for _, e := range evts {
		if e.SessionID == "s-002" && e.Event == EventSessionExited {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected EventSessionExited, got none")
	}
}

func TestAnalyzer_TransitionCompleted(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	sess := &session.Session{ID: "s-003", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	lister := &mockSessionLister{sessions: []*session.Session{sess}}
	sm := newStatusMap()
	sm.set("s-003", session.StatusRunning)

	ch := bus.Subscribe("test-collector")

	analyzer := NewAnalyzer(lister, sm.detector(), bus, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	analyzer.Start(ctx)
	time.Sleep(30 * time.Millisecond)

	// Transition running → idle = completed.
	sm.set("s-003", session.StatusIdle)

	evts := drainEvents(ch, 200*time.Millisecond)
	analyzer.Stop()

	found := false
	for _, e := range evts {
		if e.SessionID == "s-003" && e.Event == EventSessionCompleted {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected EventSessionCompleted, got none")
	}
}

func TestAnalyzer_NoTransition(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	sess := &session.Session{ID: "s-004", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	lister := &mockSessionLister{sessions: []*session.Session{sess}}
	sm := newStatusMap()
	sm.set("s-004", session.StatusRunning)

	ch := bus.Subscribe("test-collector")

	analyzer := NewAnalyzer(lister, sm.detector(), bus, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	analyzer.Start(ctx)

	// Status stays running — no events should be published.
	evts := drainEvents(ch, 150*time.Millisecond)
	analyzer.Stop()

	for _, e := range evts {
		if e.SessionID == "s-004" {
			t.Errorf("expected no events for s-004, got %v", e.Event)
		}
	}
}

func TestAnalyzer_StaleCleanup(t *testing.T) {
	bus := NewBus()
	defer bus.Close()

	sess := &session.Session{ID: "s-005", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	lister := &mockSessionLister{sessions: []*session.Session{sess}}
	sm := newStatusMap()
	sm.set("s-005", session.StatusRunning)

	analyzer := NewAnalyzer(lister, sm.detector(), bus, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	analyzer.Start(ctx)

	// Wait for initial poll to record the session.
	time.Sleep(30 * time.Millisecond)

	// Remove session from lister (simulates session removal from registry).
	lister.setSessions(nil)

	// Wait for a few polls to clean up stale entry.
	time.Sleep(50 * time.Millisecond)
	analyzer.Stop()

	// Verify internal lastStatus map is cleaned up.
	analyzer.mu.Lock()
	defer analyzer.mu.Unlock()
	if _, exists := analyzer.lastStatus["s-005"]; exists {
		t.Error("stale session s-005 should have been cleaned from lastStatus")
	}
}
