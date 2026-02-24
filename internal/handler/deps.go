package handler

import (
	"context"

	"github.com/execute008/ocgw/internal/events"
	"github.com/execute008/ocgw/internal/session"
)

// TmuxOperator is the subset of session.Executor that SessionHandler needs.
// Defined here so the handler package can be tested without tmux.
type TmuxOperator interface {
	CreateSession(ctx context.Context, id, workdir string) error
	KillSession(ctx context.Context, id string) error
}

// StatusDetector abstracts status detection for testability.
// The production implementation calls session.DetectStatus.
type StatusDetector func(ctx context.Context, sessionID string) session.Status

// StreamOperator is the subset of session.Executor that StreamHandler needs
// for forwarding input and resize commands to tmux sessions.
type StreamOperator interface {
	SendKeys(ctx context.Context, id string, keys string) error
	ResizePane(ctx context.Context, id string, cols, rows int) error
	GetPaneTTY(ctx context.Context, id string) (string, error)
	HasSession(ctx context.Context, id string) bool
}

// PTYStreamerManager manages per-session PTY streamers. It abstracts streamer
// lifecycle so the handler package doesn't import the pty package directly.
type PTYStreamerManager interface {
	GetOrStartStreamer(ctx context.Context, sessionID string, ptsPath string) (PTYSubscription, error)
}

// PTYSubscription represents a subscription to a streamer's PTY output.
// Subscribe returns a channel of raw PTY bytes; closeSlow is called when
// the subscriber cannot keep up.
type PTYSubscription interface {
	Subscribe(id string, closeSlow func()) <-chan []byte
	Unsubscribe(id string)
}

// EventSubscriber abstracts the event bus for the handler package.
// Subscribe returns a channel delivering session events; Unsubscribe
// removes the subscriber and closes the channel.
type EventSubscriber interface {
	Subscribe(id string) <-chan events.SessionEvent
	Unsubscribe(id string)
}

// TokenManager abstracts the FCM token store for the handler package.
// Defined here (consumer-side) so the handler can be tested without importing
// the notify package directly.
type TokenManager interface {
	SetToken(principalID string, token string)
	GetToken(principalID string) (string, bool)
}
