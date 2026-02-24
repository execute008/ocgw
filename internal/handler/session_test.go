package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/session"
)

// ---------------------------------------------------------------------------
// Mock types
// ---------------------------------------------------------------------------

// mockTmux implements TmuxOperator for testing.
type mockTmux struct {
	createErr    error
	killErr      error
	createCalled bool
	killCalled   bool
	lastCreateID string
}

func (m *mockTmux) CreateSession(_ context.Context, id, _ string) error {
	m.createCalled = true
	m.lastCreateID = id
	return m.createErr
}

func (m *mockTmux) KillSession(_ context.Context, _ string) error {
	m.killCalled = true
	return m.killErr
}

// mockDetectStatus returns a fixed status for any session.
func mockDetectStatus(status session.Status) StatusDetector {
	return func(_ context.Context, _ string) session.Status {
		return status
	}
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// setupRouter mounts session routes on a chi router (pure handler testing, no auth).
func setupRouter(h *SessionHandler) chi.Router {
	r := chi.NewRouter()
	r.Post("/sessions", h.Create)
	r.Get("/sessions", h.List)
	r.Get("/sessions/{id}", h.Get)
	r.Delete("/sessions/{id}", h.Delete)
	return r
}

// setupAuthRouter mounts session routes with auth middleware.
func setupAuthRouter(h *SessionHandler, jwtSecret, openclawToken string) chi.Router {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(jwtSecret, openclawToken))
		r.With(auth.RequirePermission(auth.PermCreateSession)).Post("/sessions", h.Create)
		r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions", h.List)
		r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions/{id}", h.Get)
		r.With(auth.RequirePermission(auth.PermStopSession)).Delete("/sessions/{id}", h.Delete)
	})
	return r
}

// newHandler creates a SessionHandler with the given mock and default detectStatus.
func newHandler(mock *mockTmux, reg *session.Registry, maxSessions int) *SessionHandler {
	return NewSessionHandler(reg, mock, maxSessions, mockDetectStatus(session.StatusRunning), nil)
}

// newHandlerWithStatus creates a SessionHandler with a custom status detector.
func newHandlerWithStatus(mock *mockTmux, reg *session.Registry, maxSessions int, status session.Status) *SessionHandler {
	return NewSessionHandler(reg, mock, maxSessions, mockDetectStatus(status), nil)
}

const testJWTSecret = "test-jwt-secret-key-32bytes!!"
const testOpenclawToken = "test-openclaw-token-xyz"

// makeJWT creates a HS256 JWT signed with the given secret and expiry.
func makeJWT(secret string, expiry time.Time) string {
	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(expiry),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := token.SignedString([]byte(secret))
	if err != nil {
		panic("makeJWT: " + err.Error())
	}
	return s
}

// decodeJSON decodes the response body into the given type.
func decodeJSON[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(w.Body).Decode(&v); err != nil {
		t.Fatalf("decoding JSON response: %v (body: %s)", err, w.Body.String())
	}
	return v
}

// addSessionToRegistry adds a session directly to the registry for test setup.
func addSessionToRegistry(reg *session.Registry, id, name, workdir string) *session.Session {
	sess := &session.Session{
		ID:        id,
		Name:      name,
		Workdir:   workdir,
		CreatedAt: time.Now(),
	}
	reg.Add(sess)
	return sess
}

// ---------------------------------------------------------------------------
// POST /sessions tests
// ---------------------------------------------------------------------------

func TestCreate_Success(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "test-session"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", w.Code, w.Body.String())
	}

	var resp session.SessionWithStatus
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}

	if !strings.HasPrefix(resp.ID, "s-") {
		t.Errorf("ID = %q, want s- prefix", resp.ID)
	}
	if resp.Name != "test-session" {
		t.Errorf("Name = %q, want %q", resp.Name, "test-session")
	}
	if resp.Workdir != workdir {
		t.Errorf("Workdir = %q, want %q", resp.Workdir, workdir)
	}
	if resp.Status != session.StatusIdle {
		t.Errorf("Status = %q, want %q", resp.Status, session.StatusIdle)
	}
	if resp.CreatedAt.IsZero() {
		t.Error("CreatedAt should not be zero")
	}
	if !mock.createCalled {
		t.Error("mock CreateSession should have been called")
	}
	if reg.Count() != 1 {
		t.Errorf("registry count = %d, want 1", reg.Count())
	}
}

func TestCreate_MissingWorkdir(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	body := `{"name": "test"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if !strings.Contains(resp["error"], "workdir is required") {
		t.Errorf("error = %q, want to contain 'workdir is required'", resp["error"])
	}
}

func TestCreate_InvalidWorkdir(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	body := `{"workdir": "/nonexistent/path/xyz123", "name": "test"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if !strings.Contains(resp["error"], "workdir does not exist") {
		t.Errorf("error = %q, want to contain 'workdir does not exist'", resp["error"])
	}
}

func TestCreate_WorkdirIsFile(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	// Create a temp file (not a directory).
	tmpFile := t.TempDir() + "/notadir.txt"
	if err := os.WriteFile(tmpFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("creating temp file: %v", err)
	}

	body := `{"workdir": "` + tmpFile + `", "name": "test"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestCreate_MaxSessionsReached(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 2)
	router := setupRouter(h)

	// Pre-fill registry to capacity.
	addSessionToRegistry(reg, "s-aaa111", "sess1", "/tmp")
	addSessionToRegistry(reg, "s-bbb222", "sess2", "/tmp")

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "test"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if !strings.Contains(resp["error"], "maximum concurrent sessions") {
		t.Errorf("error = %q, want to contain 'maximum concurrent sessions'", resp["error"])
	}
}

func TestCreate_TmuxFailure_Rollback(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{createErr: errors.New("tmux not available")}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "test"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body = %s", w.Code, w.Body.String())
	}

	// Verify rollback: session should NOT remain in registry.
	if reg.Count() != 0 {
		t.Errorf("registry count = %d, want 0 (rollback failed)", reg.Count())
	}
}

func TestCreate_InvalidJSON(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	req := httptest.NewRequest("POST", "/sessions", strings.NewReader("not json"))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// GET /sessions tests
// ---------------------------------------------------------------------------

func TestList_Empty(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	req := httptest.NewRequest("GET", "/sessions", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp struct {
		Sessions []session.SessionWithStatus `json:"sessions"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(resp.Sessions) != 0 {
		t.Errorf("sessions length = %d, want 0", len(resp.Sessions))
	}
}

func TestList_WithSessions(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusRunning)
	router := setupRouter(h)

	addSessionToRegistry(reg, "s-aaa111", "sess1", "/tmp")
	addSessionToRegistry(reg, "s-bbb222", "sess2", "/home")

	req := httptest.NewRequest("GET", "/sessions", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp struct {
		Sessions []session.SessionWithStatus `json:"sessions"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(resp.Sessions) != 2 {
		t.Fatalf("sessions length = %d, want 2", len(resp.Sessions))
	}

	for _, s := range resp.Sessions {
		if s.Status != session.StatusRunning {
			t.Errorf("session %s status = %q, want %q", s.ID, s.Status, session.StatusRunning)
		}
		if s.ID == "" {
			t.Error("session ID should not be empty")
		}
	}
}

// ---------------------------------------------------------------------------
// GET /sessions/{id} tests
// ---------------------------------------------------------------------------

func TestGet_Found(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusIdle)
	router := setupRouter(h)

	addSessionToRegistry(reg, "s-abc123", "my-session", "/tmp/work")

	req := httptest.NewRequest("GET", "/sessions/s-abc123", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp session.SessionWithStatus
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}

	if resp.ID != "s-abc123" {
		t.Errorf("ID = %q, want %q", resp.ID, "s-abc123")
	}
	if resp.Name != "my-session" {
		t.Errorf("Name = %q, want %q", resp.Name, "my-session")
	}
	if resp.Status != session.StatusIdle {
		t.Errorf("Status = %q, want %q", resp.Status, session.StatusIdle)
	}
}

func TestGet_NotFound(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	req := httptest.NewRequest("GET", "/sessions/s-nonexist", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if !strings.Contains(resp["error"], "session not found") {
		t.Errorf("error = %q, want to contain 'session not found'", resp["error"])
	}
}

// ---------------------------------------------------------------------------
// DELETE /sessions/{id} tests
// ---------------------------------------------------------------------------

func TestDelete_Found(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	addSessionToRegistry(reg, "s-del111", "to-delete", "/tmp")

	req := httptest.NewRequest("DELETE", "/sessions/s-del111", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if resp["message"] != "session stopped" {
		t.Errorf("message = %q, want %q", resp["message"], "session stopped")
	}

	if !mock.killCalled {
		t.Error("mock KillSession should have been called")
	}

	// Session should be removed from registry.
	if _, ok := reg.Get("s-del111"); ok {
		t.Error("session should have been removed from registry")
	}
}

func TestDelete_NotFound_Idempotent(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupRouter(h)

	req := httptest.NewRequest("DELETE", "/sessions/s-nonexist", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (idempotent); body = %s", w.Code, w.Body.String())
	}

	resp := decodeJSON[map[string]string](t, w)
	if !strings.Contains(resp["message"], "not found or already stopped") {
		t.Errorf("message = %q, want to contain 'not found or already stopped'", resp["message"])
	}

	if mock.killCalled {
		t.Error("mock KillSession should NOT have been called for non-existent session")
	}
}

// ---------------------------------------------------------------------------
// writeJSON / writeError tests
// ---------------------------------------------------------------------------

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, map[string]string{"key": "value"})

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if resp["key"] != "value" {
		t.Errorf("key = %q, want %q", resp["key"], "value")
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	writeError(w, http.StatusBadRequest, "something went wrong")

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if resp["error"] != "something went wrong" {
		t.Errorf("error = %q, want %q", resp["error"], "something went wrong")
	}
}

// ---------------------------------------------------------------------------
// Auth integration tests
// ---------------------------------------------------------------------------

func TestCreate_WithAuth_JWT(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "auth-test"}`

	token := makeJWT(testJWTSecret, time.Now().Add(time.Hour))
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (JWT auth should pass); body = %s", w.Code, w.Body.String())
	}
}

func TestCreate_WithAuth_Openclaw(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "openclaw-test"}`

	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// openclaw has PermCreateSession, so this should succeed.
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (openclaw has PermCreateSession); body = %s", w.Code, w.Body.String())
	}
}

func TestDelete_OpenclawForbidden(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-ocl111", "oc-sess", "/tmp")

	// Openclaw does NOT have PermStopSession.
	req := httptest.NewRequest("DELETE", "/sessions/s-ocl111", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (openclaw cannot stop sessions); body = %s", w.Code, w.Body.String())
	}
}

func TestDelete_HumanAllowed(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-hum111", "human-sess", "/tmp")

	// Human JWT has PermStopSession.
	token := makeJWT(testJWTSecret, time.Now().Add(time.Hour))
	req := httptest.NewRequest("DELETE", "/sessions/s-hum111", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (human can stop sessions); body = %s", w.Code, w.Body.String())
	}
}

func TestCreate_NoAuth(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandler(mock, reg, 10)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	workdir := t.TempDir()
	body := `{"workdir": "` + workdir + `", "name": "no-auth"}`
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(body))
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (no auth token); body = %s", w.Code, w.Body.String())
	}
}

func TestList_WithAuth_Openclaw(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusRunning)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-lst111", "list-sess", "/tmp")

	// Openclaw has PermListSessions.
	req := httptest.NewRequest("GET", "/sessions", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (openclaw can list sessions); body = %s", w.Code, w.Body.String())
	}
}

func TestGet_WithAuth_Openclaw(t *testing.T) {
	reg := session.NewRegistry()
	mock := &mockTmux{}
	h := newHandlerWithStatus(mock, reg, 10, session.StatusIdle)
	router := setupAuthRouter(h, testJWTSecret, testOpenclawToken)

	addSessionToRegistry(reg, "s-get111", "get-sess", "/tmp")

	// Openclaw has PermListSessions (used for Get too).
	req := httptest.NewRequest("GET", "/sessions/s-get111", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (openclaw can get session); body = %s", w.Code, w.Body.String())
	}
}
