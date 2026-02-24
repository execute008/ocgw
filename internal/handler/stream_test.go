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
	"github.com/execute008/ocgw/internal/session"
)

// ---------------------------------------------------------------------------
// Mock types for stream tests (thread-safe for concurrent access)
// ---------------------------------------------------------------------------

// mockStreamOperator implements StreamOperator for testing.
// All fields are protected by mu since the handler runs in a separate goroutine.
type mockStreamOperator struct {
	mu sync.Mutex

	sendKeysCalled   bool
	lastSendKeysID   string
	lastSendKeysData string
	sendKeysErr      error

	resizeCalled   bool
	lastResizeCols int
	lastResizeRows int
	resizeErr      error

	paneTTY    string
	paneTTYErr error

	hasSession bool
}

func (m *mockStreamOperator) SendKeys(_ context.Context, id string, keys string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sendKeysCalled = true
	m.lastSendKeysID = id
	m.lastSendKeysData = keys
	return m.sendKeysErr
}

func (m *mockStreamOperator) ResizePane(_ context.Context, _ string, cols, rows int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resizeCalled = true
	m.lastResizeCols = cols
	m.lastResizeRows = rows
	return m.resizeErr
}

func (m *mockStreamOperator) GetPaneTTY(_ context.Context, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paneTTY, m.paneTTYErr
}

func (m *mockStreamOperator) HasSession(_ context.Context, _ string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hasSession
}

// getSendKeysState returns a snapshot of SendKeys call state.
func (m *mockStreamOperator) getSendKeysState() (called bool, id, data string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sendKeysCalled, m.lastSendKeysID, m.lastSendKeysData
}

// getResizeState returns a snapshot of ResizePane call state.
func (m *mockStreamOperator) getResizeState() (called bool, cols, rows int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resizeCalled, m.lastResizeCols, m.lastResizeRows
}

// mockStreamerManager implements PTYStreamerManager for testing.
type mockStreamerManager struct {
	subscription PTYSubscription
	err          error
}

func (m *mockStreamerManager) GetOrStartStreamer(_ context.Context, _ string, _ string) (PTYSubscription, error) {
	return m.subscription, m.err
}

// mockSubscription implements PTYSubscription for testing.
type mockSubscription struct {
	ch    chan []byte
	subID string
}

func (m *mockSubscription) Subscribe(id string, _ func()) <-chan []byte {
	m.subID = id
	return m.ch
}

func (m *mockSubscription) Unsubscribe(_ string) {}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// setupStreamRouter creates a chi router with the stream handler, injecting
// auth principal via a test middleware.
func setupStreamRouter(h *StreamHandler, principal *auth.Principal) chi.Router {
	r := chi.NewRouter()
	// Inject principal into context via test middleware.
	if principal != nil {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := auth.WithPrincipal(r.Context(), *principal)
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	r.Get("/sessions/{id}/stream", h.HandleStream)
	return r
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestHandleStream_SessionNotFound(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	mgr := &mockStreamerManager{}

	h := NewStreamHandler(reg, op, mgr)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)

	// Session does not exist in registry.
	req := httptest.NewRequest("GET", "/sessions/s-nonexist/stream", nil)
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

func TestHandleStream_NoAuth(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	mgr := &mockStreamerManager{}

	h := NewStreamHandler(reg, op, mgr)

	// No principal in context.
	router := setupStreamRouter(h, nil)

	// Add a session so the 404 check passes.
	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	req := httptest.NewRequest("GET", "/sessions/s-abc123/stream", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body = %s", w.Code, w.Body.String())
	}
}

func TestHandleStream_InputForwarded(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	// Add session.
	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	// Human principal has PermSendInput.
	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Connect via WebSocket.
	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send input message.
	msg := `{"type":"input","data":"test\n"}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing input message: %v", err)
	}

	// Give the handler time to process the message.
	time.Sleep(200 * time.Millisecond)

	called, id, data := op.getSendKeysState()
	if !called {
		t.Error("SendKeys should have been called")
	}
	if id != "s-abc123" {
		t.Errorf("SendKeys ID = %q, want %q", id, "s-abc123")
	}
	if data != "test\n" {
		t.Errorf("SendKeys data = %q, want %q", data, "test\n")
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleStream_InputRejectedForOpenclaw(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	// Openclaw principal does NOT have PermSendInput.
	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send input message as openclaw.
	msg := `{"type":"input","data":"malicious\n"}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing input message: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	called, _, _ := op.getSendKeysState()
	if called {
		t.Error("SendKeys should NOT have been called for openclaw (no PermSendInput)")
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleStream_ResizeForwarded(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send resize message.
	msg := `{"type":"resize","cols":120,"rows":40}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing resize message: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	called, cols, rows := op.getResizeState()
	if !called {
		t.Error("ResizePane should have been called")
	}
	if cols != 120 {
		t.Errorf("ResizePane cols = %d, want 120", cols)
	}
	if rows != 40 {
		t.Errorf("ResizePane rows = %d, want 40", rows)
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleStream_ResizeInvalidDimensions(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send resize with invalid dimensions (cols=0, rows=-1).
	msg := `{"type":"resize","cols":0,"rows":-1}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing resize message: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	called, _, _ := op.getResizeState()
	if called {
		t.Error("ResizePane should NOT have been called for invalid dimensions")
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleStream_BinaryOutput(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Pre-load PTY output into mock subscription channel.
	testOutput := []byte("\x1b[32mhello terminal\x1b[0m")
	subCh <- testOutput

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Read binary frame from WebSocket.
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("reading WebSocket: %v", err)
	}
	if typ != websocket.MessageBinary {
		t.Errorf("message type = %v, want Binary", typ)
	}
	if string(data) != string(testOutput) {
		t.Errorf("data = %q, want %q", data, testOutput)
	}

	c.Close(websocket.StatusNormalClosure, "")
}

func TestHandleStream_MalformedJSON(t *testing.T) {
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-abc123", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-abc123/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send malformed JSON — should not panic.
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"invalid`)); err != nil {
		t.Fatalf("writing malformed JSON: %v", err)
	}

	// Send a valid message after the malformed one to prove connection is still alive.
	msg := `{"type":"resize","cols":80,"rows":24}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing valid message after malformed: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	// The valid resize should have been processed.
	called, _, _ := op.getResizeState()
	if !called {
		t.Error("ResizePane should have been called after malformed JSON (connection still alive)")
	}

	c.Close(websocket.StatusNormalClosure, "")
}
