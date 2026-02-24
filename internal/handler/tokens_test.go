package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/session"
)

// ---------------------------------------------------------------------------
// Mock types for token handler tests
// ---------------------------------------------------------------------------

// mockTokenStore implements TokenManager for testing.
type mockTokenStore struct {
	tokens map[string]string
}

func newMockTokenStore() *mockTokenStore {
	return &mockTokenStore{tokens: make(map[string]string)}
}

func (m *mockTokenStore) SetToken(principalID, token string) {
	m.tokens[principalID] = token
}

func (m *mockTokenStore) GetToken(principalID string) (string, bool) {
	tok, ok := m.tokens[principalID]
	return tok, ok
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// setupTokenRouter creates a chi router with the token handler, injecting
// auth principal via a test middleware.
func setupTokenRouter(h *TokenHandler, principal *auth.Principal) chi.Router {
	r := chi.NewRouter()
	if principal != nil {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := auth.WithPrincipal(r.Context(), *principal)
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	r.Post("/device-tokens", h.RegisterToken)
	return r
}

// setupAuthTokenRouter creates a chi router with real auth middleware.
func setupAuthTokenRouter(h *TokenHandler) chi.Router {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(testJWTSecret, testOpenclawToken))
		r.With(auth.RequirePermission(auth.PermCreateSession)).Post("/device-tokens", h.RegisterToken)
	})
	return r
}

// ---------------------------------------------------------------------------
// Token registration handler tests
// ---------------------------------------------------------------------------

func TestRegisterToken_Success(t *testing.T) {
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupTokenRouter(h, &principal)

	body := `{"token": "fcm_token_123"}`
	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body = %s", w.Code, w.Body.String())
	}

	// Verify token was stored with the correct principal ID.
	tok, ok := store.GetToken("human")
	if !ok {
		t.Fatal("expected token to be stored for 'human'")
	}
	if tok != "fcm_token_123" {
		t.Errorf("stored token = %q, want %q", tok, "fcm_token_123")
	}
}

func TestRegisterToken_MissingToken(t *testing.T) {
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupTokenRouter(h, &principal)

	body := `{}`
	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestRegisterToken_EmptyToken(t *testing.T) {
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupTokenRouter(h, &principal)

	body := `{"token": ""}`
	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestRegisterToken_InvalidJSON(t *testing.T) {
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	principal := auth.Principal{Kind: auth.KindHuman, Permissions: auth.HumanPermissions}
	router := setupTokenRouter(h, &principal)

	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader("not json"))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestRegisterToken_NoAuth(t *testing.T) {
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	// No principal in context.
	router := setupTokenRouter(h, nil)

	body := `{"token": "fcm_token_123"}`
	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body = %s", w.Code, w.Body.String())
	}
}

func TestRegisterToken_OpenclawCanRegister(t *testing.T) {
	// openclaw has PermCreateSession which guards /device-tokens.
	store := newMockTokenStore()
	h := NewTokenHandler(store)

	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupTokenRouter(h, &principal)

	body := `{"token": "fcm_openclaw_token"}`
	req := httptest.NewRequest("POST", "/device-tokens", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (openclaw has PermCreateSession); body = %s", w.Code, w.Body.String())
	}

	tok, ok := store.GetToken("openclaw")
	if !ok {
		t.Fatal("expected token stored for 'openclaw'")
	}
	if tok != "fcm_openclaw_token" {
		t.Errorf("stored token = %q, want %q", tok, "fcm_openclaw_token")
	}
}

// ---------------------------------------------------------------------------
// INFR-02 Verification: openclaw API access permissions
//
// These tests verify that openclaw can access all read/session endpoints
// but is rejected on input-sending endpoints. This directly validates
// the INFR-02 requirement (openclaw API access).
// ---------------------------------------------------------------------------

func TestINFR02_OpenclawCanCreateSession(t *testing.T) {
	// Verify openclaw can POST /sessions (PermCreateSession).
	// Already tested in session_test.go (TestCreate_WithAuth_Openclaw),
	// referenced here for INFR-02 traceability.
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "infr02-create"}`

	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("INFR-02: openclaw POST /sessions status = %d, want 201; body = %s", w.Code, w.Body.String())
	}
}

func TestINFR02_OpenclawCanListSessions(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusRunning)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-infr02", "test", "/tmp")

	req := httptest.NewRequest("GET", "/sessions", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("INFR-02: openclaw GET /sessions status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
}

func TestINFR02_OpenclawCanGetSession(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusIdle)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-infr02-get", "test", "/tmp")

	req := httptest.NewRequest("GET", "/sessions/s-infr02-get", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("INFR-02: openclaw GET /sessions/{id} status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
}

func TestINFR02_OpenclawCanConnectStream(t *testing.T) {
	// INFR-02: openclaw has PermAttachSession → WS upgrade should succeed.
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-infr02-ws", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-infr02-ws/stream", nil)
	if err != nil {
		t.Fatalf("INFR-02: openclaw WS /sessions/{id}/stream dial failed: %v", err)
	}
	defer c.CloseNow()

	c.Close(websocket.StatusNormalClosure, "")
}

func TestINFR02_OpenclawCanConnectEventStream(t *testing.T) {
	// INFR-02: openclaw has PermAttachSession → event WS upgrade should succeed.
	reg := session.NewRegistry()
	sess := &session.Session{ID: "s-infr02-evt", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	sub := newMockEventSubscriber()
	h := NewEventHandler(reg, sub)

	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupEventRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-infr02-evt/events", nil)
	if err != nil {
		t.Fatalf("INFR-02: openclaw WS /sessions/{id}/events dial failed: %v", err)
	}
	defer c.CloseNow()

	c.Close(websocket.StatusNormalClosure, "")
}

func TestINFR02_OpenclawInputRejected(t *testing.T) {
	// INFR-02: openclaw does NOT have PermSendInput → input is silently rejected.
	// This references TestHandleStream_InputRejectedForOpenclaw in stream_test.go
	// which already validates this exact scenario. Both tests together provide
	// full INFR-02 coverage.
	reg := session.NewRegistry()
	op := &mockStreamOperator{paneTTY: "/dev/pts/0"}
	subCh := make(chan []byte, 16)
	sub := &mockSubscription{ch: subCh}
	mgr := &mockStreamerManager{subscription: sub}

	h := NewStreamHandler(reg, op, mgr)

	sess := &session.Session{ID: "s-infr02-input", Name: "test", Workdir: "/tmp", CreatedAt: time.Now()}
	reg.Add(sess)

	// Openclaw principal — no PermSendInput.
	principal := auth.Principal{Kind: auth.KindOpenclaw, Permissions: auth.OpenclawPermissions}
	router := setupStreamRouter(h, &principal)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/sessions/s-infr02-input/stream", nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer c.CloseNow()

	// Send input as openclaw — should be silently rejected.
	msg := `{"type":"input","data":"should-not-be-forwarded\n"}`
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("writing input: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	called, _, _ := op.getSendKeysState()
	if called {
		t.Error("INFR-02 VIOLATION: SendKeys should NOT be called for openclaw (no PermSendInput)")
	}

	c.Close(websocket.StatusNormalClosure, "")
}
