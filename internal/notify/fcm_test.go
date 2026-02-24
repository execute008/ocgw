package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/execute008/ocgw/internal/events"
)

func TestNotifier_NoOpMode(t *testing.T) {
	store := NewTokenStore()

	// Empty credential file → no-op mode (client is nil).
	notifier, err := NewNotifier(context.Background(), "", store)
	if err != nil {
		t.Fatalf("NewNotifier with empty cred file: %v", err)
	}

	// Store a token so there's something to send to.
	store.SetToken("human", "fcm-token-123")

	// Send should return without panic or error.
	notifier.Send(context.Background(), events.SessionEvent{
		Event:     events.EventSessionNeedsInput,
		SessionID: "s-test",
		Timestamp: time.Now(),
	})
}

func TestNotifier_NoOpMode_NoTokens(t *testing.T) {
	store := NewTokenStore()

	notifier, err := NewNotifier(context.Background(), "", store)
	if err != nil {
		t.Fatalf("NewNotifier: %v", err)
	}

	// Send with no tokens and no-op mode — should not panic.
	notifier.Send(context.Background(), events.SessionEvent{
		Event:     events.EventSessionExited,
		SessionID: "s-empty",
		Timestamp: time.Now(),
	})
}

// ---------------------------------------------------------------------------
// isUnregistered error classification tests
// ---------------------------------------------------------------------------

func TestIsUnregistered_WithUNREGISTERED(t *testing.T) {
	err := errors.New("HTTP 404: UNREGISTERED - the token is no longer valid")
	if !isUnregistered(err) {
		t.Error("expected isUnregistered=true for error containing UNREGISTERED")
	}
}

func TestIsUnregistered_WithNOT_FOUND(t *testing.T) {
	err := errors.New("NOT_FOUND: token not found in FCM")
	if !isUnregistered(err) {
		t.Error("expected isUnregistered=true for error containing NOT_FOUND")
	}
}

func TestIsUnregistered_WithINVALID_ARGUMENT(t *testing.T) {
	err := errors.New("INVALID_ARGUMENT: malformed token")
	if isUnregistered(err) {
		t.Error("expected isUnregistered=false for INVALID_ARGUMENT")
	}
}

func TestIsUnregistered_GenericError(t *testing.T) {
	err := errors.New("connection timeout")
	if isUnregistered(err) {
		t.Error("expected isUnregistered=false for generic error")
	}
}
