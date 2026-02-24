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

	"github.com/execute008/ocgw/internal/session"
)

// EventHandler handles WebSocket connections for session event streaming.
// It subscribes to the event bus and delivers filtered events as JSON text
// frames to connected clients.
type EventHandler struct {
	registry *session.Registry
	eventSub EventSubscriber
}

// NewEventHandler creates a new EventHandler.
func NewEventHandler(registry *session.Registry, eventSub EventSubscriber) *EventHandler {
	return &EventHandler{
		registry: registry,
		eventSub: eventSub,
	}
}

// HandleEventStream is the HTTP handler for WS /sessions/{id}/events.
// It upgrades the connection to WebSocket, subscribes to the event bus,
// and writes filtered session events as JSON text frames.
func (h *EventHandler) HandleEventStream(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	// Check session exists before WebSocket upgrade (can still send HTTP errors).
	if _, ok := h.registry.Get(id); !ok {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	// Upgrade to WebSocket.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		// Accept already wrote the HTTP error response.
		return
	}
	defer c.CloseNow()

	// CRITICAL: Create a fresh context — do NOT use r.Context() after Accept.
	// r.Context() is tied to the HTTP request lifecycle and will be cancelled
	// when the handler returns, but the WebSocket connection outlives the
	// initial HTTP request (Pitfall 4).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Generate a unique subscriber ID.
	subID := fmt.Sprintf("evt-%s-%d", id, time.Now().UnixNano())

	// Subscribe to event bus.
	ch := h.eventSub.Subscribe(subID)
	defer h.eventSub.Unsubscribe(subID)

	// Read drain goroutine: required by coder/websocket to process control
	// frames (ping/pong/close). On read error, cancel the write loop.
	go func() {
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()

	// Write loop: range over event channel, filter by session ID, write JSON.
	for {
		select {
		case event, ok := <-ch:
			if !ok {
				// Channel closed (unsubscribed or bus closed).
				return
			}
			if event.SessionID != id {
				continue // Only deliver events for this session.
			}

			data, err := json.Marshal(event)
			if err != nil {
				slog.Error("failed to marshal event", "session", id, "error", err)
				continue
			}

			if err := c.Write(ctx, websocket.MessageText, data); err != nil {
				return // Write failed — connection closed.
			}

		case <-ctx.Done():
			return
		}
	}
}
