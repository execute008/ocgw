package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/events"
	"github.com/execute008/ocgw/internal/session"
)

// ---------------------------------------------------------------------------
// Mock types for event handler tests (thread-safe)
// ---------------------------------------------------------------------------

// mockEventSubscriber implements EventSubscriber for testing.
type mockEventSubscriber struct {
	mu      sync.Mutex
	subs    map[string]chan events.SessionEvent
	closeCh chan struct{} // closed when all channels should close
}

func newMockEventSubscriber() *mockEventSubscriber {
	return &mockEventSubscriber{
		subs:    make(map[string]chan events.SessionEvent),
		closeCh: make(chan struct{}),
	}
}

func (m *mockEventSubscriber) Subscribe(id string) <-chan events.SessionEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan events.SessionEvent, 64)
	m.subs[id] = ch
	return ch
}

func (m *mockEventSubscriber) Unsubscribe(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ch, ok := m.subs[id]; ok {
		close(ch)
		delete(m.subs, id)
	}
}

// pushEvent sends an event to all current subscribers.
func (m *mockEventSubscriber) pushEvent(event events.SessionEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ch := range m.subs {
		select {
		case ch <- event:
		default:
		}
	}
}

// subscriberCount returns the number of active subscribers.
func (m *mockEventSubscriber) subscriberCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.subs)
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// setupEventRouter creates a chi router with the event handler, injecting
// auth principal via a test middleware.
func setupEventRouter(h *EventHandler, principal *auth.Principal) chi.Router {
	r := chi.NewRouter()
	if principal != nil {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := auth.WithPrincipal(r.Context(), *principal)
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	r.Get("/sessions/{id}/events", h.HandleEventStream)
	return r
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestHandleEventStream_EventDelivery(t *testing.T) {
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-evt001", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupEventRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-evt001/events", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Wait for the handler to subscribe.
	time.Sleep(100 * time.Millisecond)

	// Push event matching our session ID.
	sub.pushEvent(events.SessionEvent{
		Event:          events.EventSessionNeedsInput,
		SessionID:      "s-evt001",
		Timestamp:      time.Now(),
		PreviousStatus: "running",
		CurrentStatus:  "needs_input",
	})

	// Read the event from WebSocket.
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("reading WebSocket: %v", err)
	}
	if typ != websocket.MessageText {
		t.Errorf("message type = %v, want Text", typ)
	}

	var got events.SessionEvent
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshalling event: %v", err)
	}
	if got.Event != events.EventSessionNeedsInput {
		t.Errorf("event type = %q, want %q", got.Event, events.EventSessionNeedsInput)
	}
	if got.SessionID != "s-evt001" {
		t.Errorf("session ID = %q, want %q", got.SessionID, "s-evt001")
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleEventStream_Filtering(t *testing.T) {
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-evt002", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupEventRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-evt002/events", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	time.Sleep(100 * time.Millisecond)

	// Push event for a DIFFERENT session ID — should be filtered out.
	sub.pushEvent(events.SessionEvent{
		Event:     events.EventSessionExited,
		SessionID: "s-other",
		Timestamp: time.Now(),
	})

	// Push event for our session — should be delivered.
	sub.pushEvent(events.SessionEvent{
		Event:     events.EventSessionCompleted,
		SessionID: "s-evt002",
		Timestamp: time.Now(),
	})

	// Read — should get the matching event, not the filtered one.
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("reading WebSocket: %v", err)
	}
	if typ != websocket.MessageText {
		t.Errorf("message type = %v, want Text", typ)
	}

	var got events.SessionEvent
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshalling event: %v", err)
	}
	if got.SessionID != "s-evt002" {
		t.Errorf("got event for session %q, want %q", got.SessionID, "s-evt002")
	}
	if got.Event != events.EventSessionCompleted {
		t.Errorf("event type = %q, want %q", got.Event, events.EventSessionCompleted)
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleEventStream_SessionNotFound(t *testing.T) {
	reg := session.NewRegistry() // empty — no sessions
	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupEventRouter(h, &principal)

	req := httptest.NewRequest("GET", "/sessions/s-nonexist/events", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %s", w.Code, w.Body.String())
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if resp["error"] != "session not found" {
		t.Errorf("error = %q, want %q", resp["error"], "session not found")
	}
}

func TestHandleEventStream_NoAuth(t *testing.T) {
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-evt003", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	// No principal in context — the handler itself doesn't check auth
	// (auth is enforced by middleware in the real router), but
	// we add the event handler without auth middleware to verify it
	// still upgrades the WS successfully. In the real app, RequireAuth
	// middleware rejects unauthenticated requests before they reach the handler.
	//
	// For this test, we verify that the router without auth middleware
	// returns 401 by checking the handler's behavior when no auth middleware
	// is present. The EventHandler does NOT itself check auth — it relies
	// on middleware. So we verify the full-stack auth with setupAuthEventRouter.
	router := setupAuthEventRouter(h)

	req := httptest.NewRequest("GET", "/sessions/s-evt003/events", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body = %s", w.Code, w.Body.String())
	}
}

// setupAuthEventRouter creates a chi router with auth middleware for the event handler.
func setupAuthEventRouter(h *EventHandler) chi.Router {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(testJWTSecret, testOpenclawToken))
		r.With(auth.RequirePermission(auth.PermAttachSession)).Get("/sessions/{id}/events", h.HandleEventStream)
	})
	return r
}

func TestHandleEventStream_ConcurrentClients(t *testing.T) {
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-evt004", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupEventRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Connect two WebSocket clients to the same session events.
	c1, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-evt004/events", nil)
	if err != nil {
		t.Fatalf("websocket.Dial (client 1): %v", err)
	}
	defer c1.CloseNow()

	c2, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-evt004/events", nil)
	if err != nil {
		t.Fatalf("websocket.Dial (client 2): %v", err)
	}
	defer c2.CloseNow()

	// Wait for both handlers to subscribe.
	time.Sleep(200 * time.Millisecond)

	// Push event.
	sub.pushEvent(events.SessionEvent{
		Event:     events.EventSessionNeedsInput,
		SessionID: "s-evt004",
		Timestamp: time.Now(),
	})

	// Both clients should receive the event.
	for i, c := range []*websocket.Conn{c1, c2} {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("client %d: reading WebSocket: %v", i+1, err)
		}
		var got events.SessionEvent
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("client %d: unmarshalling: %v", i+1, err)
		}
		if got.SessionID != "s-evt004" {
			t.Errorf("client %d: session ID = %q, want %q", i+1, got.SessionID, "s-evt004")
		}
	}

	c1.Close(websocket.StatusNormalClosure, "")
	c2.Close(websocket.StatusNormalClosure, "")
}

// ---------------------------------------------------------------------------
// INFR-02 verification: openclaw can connect to event stream
// ---------------------------------------------------------------------------

func TestHandleEventStream_OpenclawCanConnect(t *testing.T) {
	// INFR-02: openclaw has PermAttachSession and can connect to event WS.
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-ocl-evt", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupEventRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Openclaw should be able to upgrade to WebSocket (has PermAttachSession).
	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-ocl-evt/events", nil)
	if err != nil {
		t.Fatalf("websocket.Dial for openclaw: %v (INFR-02: openclaw should be able to connect to event stream)", err)
	}
	defer c.CloseNow()

	// Push event and verify openclaw receives it.
	time.Sleep(100 * time.Millisecond)
	sub.pushEvent(events.SessionEvent{
		Event:     events.EventSessionCompleted,
		SessionID: "s-ocl-evt",
		Timestamp: time.Now(),
	})

	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("openclaw reading event: %v", err)
	}
	var got events.SessionEvent
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshalling: %v", err)
	}
	if got.SessionID != "s-ocl-evt" {
		t.Errorf("session ID = %q, want %q", got.SessionID, "s-ocl-evt")
	}

	c.Close(websocket.StatusNormalClosure, "")
}
