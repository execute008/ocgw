package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/execute008/ocgw/internal/session"
)

// WorkdirChecker validates whether a workdir path is allowed.
// Returns true if the path is permitted. Injected from main.go
// as a closure over the config's AllowedWorkdirs.
type WorkdirChecker func(path string) bool

// SessionHandler handles HTTP requests for session CRUD operations.
type SessionHandler struct {
	registry     *session.Registry
	executor     TmuxOperator
	maxSessions  int
	detectStatus StatusDetector
	isWorkdirOk  WorkdirChecker
}

// NewSessionHandler creates a new SessionHandler.
func NewSessionHandler(registry *session.Registry, executor TmuxOperator, maxSessions int, detectStatus StatusDetector, isWorkdirOk WorkdirChecker) *SessionHandler {
	return &SessionHandler{
		registry:     registry,
		executor:     executor,
		maxSessions:  maxSessions,
		detectStatus: detectStatus,
		isWorkdirOk:  isWorkdirOk,
	}
}

// writeJSON sets Content-Type to application/json, writes the HTTP status code,
// and encodes data as JSON to the response.
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}

// writeError writes a JSON error response with the given status code and message.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// createRequest is the JSON body for POST /sessions.
type createRequest struct {
	Workdir string `json:"workdir"`
	Name    string `json:"name"`
}

// Create handles POST /sessions — creates a tmux session running opencode.
func (h *SessionHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if req.Workdir == "" {
		writeError(w, http.StatusBadRequest, "workdir is required")
		return
	}

	// Check workdir against allowlist before stat (prevents path disclosure).
	if h.isWorkdirOk != nil && !h.isWorkdirOk(req.Workdir) {
		writeError(w, http.StatusForbidden, "workdir is not in allowed directories")
		return
	}

	// Validate workdir exists and is a directory before creating tmux session.
	fi, err := os.Stat(req.Workdir)
	if err != nil || !fi.IsDir() {
		writeError(w, http.StatusBadRequest, "workdir does not exist or is not a directory")
		return
	}

	// Generate session ID with collision retry (up to 3 attempts).
	var id string
	for attempt := 0; attempt < 3; attempt++ {
		candidate, genErr := session.GenerateID()
		if genErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate session ID")
			return
		}
		if _, exists := h.registry.Get(candidate); !exists {
			id = candidate
			break
		}
		slog.Warn("session ID collision, retrying", "attempt", attempt+1, "id", candidate)
	}
	if id == "" {
		writeError(w, http.StatusInternalServerError, "failed to generate unique session ID after retries")
		return
	}

	sess := &session.Session{
		ID:        id,
		Name:      req.Name,
		Workdir:   req.Workdir,
		CreatedAt: time.Now(),
	}

	// Atomically check capacity and add session to registry.
	if !h.registry.AddIfUnderLimit(sess, h.maxSessions) {
		writeError(w, http.StatusConflict, "maximum concurrent sessions reached")
		return
	}

	// Create the tmux session. On failure, roll back the registry entry.
	if err := h.executor.CreateSession(r.Context(), sess.ID, sess.Workdir); err != nil {
		h.registry.Remove(sess.ID)
		slog.Error("failed to create tmux session", "id", sess.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session: "+err.Error())
		return
	}

	// Just created and startup confirmed — status is idle.
	writeJSON(w, http.StatusCreated, session.SessionWithStatus{
		Session: *sess,
		Status:  session.StatusIdle,
	})
}

// List handles GET /sessions — returns all sessions with live status.
func (h *SessionHandler) List(w http.ResponseWriter, r *http.Request) {
	sessions := h.registry.List()
	result := make([]session.SessionWithStatus, 0, len(sessions))
	for _, sess := range sessions {
		status := h.detectStatus(r.Context(), sess.ID)
		result = append(result, session.SessionWithStatus{
			Session: *sess,
			Status:  status,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": result})
}

// Get handles GET /sessions/{id} — returns a single session with live status.
func (h *SessionHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sess, ok := h.registry.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	status := h.detectStatus(r.Context(), sess.ID)
	writeJSON(w, http.StatusOK, session.SessionWithStatus{
		Session: *sess,
		Status:  status,
	})
}

// Delete handles DELETE /sessions/{id} — kills the tmux session idempotently.
func (h *SessionHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_, ok := h.registry.Get(id)
	if !ok {
		// Idempotent: return 200 even if session not found.
		writeJSON(w, http.StatusOK, map[string]string{"message": "session not found or already stopped"})
		return
	}

	// KillSession is already idempotent (ignores "not found" errors from tmux).
	if err := h.executor.KillSession(r.Context(), id); err != nil {
		slog.Error("failed to kill tmux session", "id", id, "error", err)
	}

	h.registry.Remove(id)
	writeJSON(w, http.StatusOK, map[string]string{"message": "session stopped"})
}
