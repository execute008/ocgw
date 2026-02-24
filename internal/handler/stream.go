package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/session"
)

// StreamHandler handles WebSocket connections for live PTY streaming.
// It upgrades HTTP to WebSocket, subscribes to PTY output via the
// PTYStreamerManager, and dispatches incoming JSON control messages
// (input and resize) to the tmux session via the StreamOperator.
type StreamHandler struct {
	registry  *session.Registry
	operator  StreamOperator
	streamers PTYStreamerManager
}

// NewStreamHandler creates a new StreamHandler.
func NewStreamHandler(registry *session.Registry, operator StreamOperator, streamers PTYStreamerManager) *StreamHandler {
	return &StreamHandler{
		registry:  registry,
		operator:  operator,
		streamers: streamers,
	}
}

// controlMessage is the JSON structure for client-to-server messages.
type controlMessage struct {
	Type string `json:"type"`           // "input" or "resize"
	Data string `json:"data,omitempty"` // for "input": the keystrokes
	Cols int    `json:"cols,omitempty"` // for "resize"
	Rows int    `json:"rows,omitempty"` // for "resize"
}

// HandleStream is the HTTP handler for WS /sessions/{id}/stream.
// It upgrades the connection to WebSocket, subscribes to PTY output,
// and runs dual read/write loops for bidirectional terminal I/O.
func (h *StreamHandler) HandleStream(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	// Check session exists before WebSocket upgrade (can still send HTTP errors).
	if _, ok := h.registry.Get(id); !ok {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	// Extract principal and check input permission.
	p, ok := auth.PrincipalFromCtx(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "no principal in context")
		return
	}
	canSendInput := p.Can(auth.PermSendInput)

	// Get PTY device path for this session's tmux pane.
	ptsPath, err := h.operator.GetPaneTTY(r.Context(), id)
	if err != nil {
		slog.Error("failed to get PTY path", "session", id, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get PTY path")
		return
	}

	// Get or start the session's PTY streamer.
	subscription, err := h.streamers.GetOrStartStreamer(r.Context(), id, ptsPath)
	if err != nil {
		slog.Error("failed to start PTY streamer", "session", id, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to start PTY streamer")
		return
	}

	// Upgrade to WebSocket.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{})
	if err != nil {
		// Accept already wrote the HTTP error response.
		return
	}
	defer c.CloseNow()

	// CRITICAL: Create a fresh context — do NOT use r.Context() after Accept.
	// r.Context() is tied to the HTTP request lifecycle and will be cancelled
	// when the handler returns, but the WebSocket connection outlives the
	// initial HTTP request (Pitfall 4 from RESEARCH.md).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set read limit for PTY interaction (64KB).
	c.SetReadLimit(65536)

	// Subscribe to PTY output.
	connID := fmt.Sprintf("%s-%d", id, time.Now().UnixNano())
	closeSlow := func() {
		c.Close(websocket.StatusPolicyViolation, "connection too slow")
	}
	msgCh := subscription.Subscribe(connID, closeSlow)
	defer subscription.Unsubscribe(connID)

	// Write loop goroutine: reads from PTY channel, writes binary frames to WebSocket.
	go func() {
		defer cancel() // cancel context when write loop exits
		for {
			select {
			case data, ok := <-msgCh:
				if !ok {
					return
				}
				if err := c.Write(ctx, websocket.MessageBinary, data); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// Read loop: reads client messages, dispatches input and resize commands.
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		if typ != websocket.MessageText {
			continue // only JSON text frames expected from client
		}

		var msg controlMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue // ignore malformed messages
		}

		switch msg.Type {
		case "input":
			if !canSendInput {
				slog.Warn("input rejected: insufficient permissions", "session", id)
				continue
			}
			if msg.Data == "" {
				continue
			}
			if err := h.operator.SendKeys(ctx, id, msg.Data); err != nil {
				slog.Error("send-keys failed", "session", id, "error", err)
			}
		case "resize":
			if msg.Cols <= 0 || msg.Rows <= 0 {
				continue
			}
			if err := h.operator.ResizePane(ctx, id, msg.Cols, msg.Rows); err != nil {
				slog.Error("resize-pane failed", "session", id, "error", err)
			}
		}
	}

	// Read loop exited — close gracefully.
	c.Close(websocket.StatusNormalClosure, "")
}
