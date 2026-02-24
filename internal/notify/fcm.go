package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"

	"github.com/execute008/ocgw/internal/events"
)

// Notifier wraps a Firebase Cloud Messaging client and a token store.
// It sends push notifications to registered FCM device tokens when
// session events occur and no WebSocket client is watching.
type Notifier struct {
	client     *messaging.Client // nil when running in no-op mode
	tokenStore *TokenStore
}

// NewNotifier initialises a Firebase app from the service account credential
// file and returns a Notifier ready to send FCM messages.
//
// If credentialFile is empty, a no-op Notifier is returned that logs a
// warning and skips all sends. This allows the gateway to run without FCM
// for local development.
func NewNotifier(ctx context.Context, credentialFile string, tokenStore *TokenStore) (*Notifier, error) {
	if credentialFile == "" {
		slog.Warn("FCM disabled (no credential file configured)")
		return &Notifier{tokenStore: tokenStore}, nil
	}

	opt := option.WithCredentialsFile(credentialFile)
	app, err := firebase.NewApp(ctx, nil, opt)
	if err != nil {
		return nil, fmt.Errorf("initialise Firebase app: %w", err)
	}

	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, fmt.Errorf("get Firebase messaging client: %w", err)
	}

	slog.Info("FCM notifier initialised", "credential_file", credentialFile)
	return &Notifier{client: client, tokenStore: tokenStore}, nil
}

// Send delivers an FCM push notification for the given session event to
// all registered device tokens. Errors are logged but never returned
// (fire-and-forget per PITFALLS.md). Tokens that FCM reports as
// UNREGISTERED or NOT_FOUND are automatically deleted from the store.
func (n *Notifier) Send(ctx context.Context, event events.SessionEvent) {
	if n.client == nil {
		return // no-op mode
	}

	tokens := n.tokenStore.GetAllTokens()
	if len(tokens) == 0 {
		return
	}

	body := notificationBody(event)

	for principalID, token := range tokens {
		msg := &messaging.Message{
			Token: token,
			Data: map[string]string{
				"event":      string(event.Event),
				"session_id": event.SessionID,
				"timestamp":  event.Timestamp.Format(time.RFC3339),
			},
			Notification: &messaging.Notification{
				Title: "Session Alert",
				Body:  body,
			},
		}

		_, err := n.client.Send(ctx, msg)
		if err != nil {
			if isUnregistered(err) {
				slog.Warn("FCM token unregistered, deleting", "principal", principalID, "error", err)
				n.tokenStore.DeleteToken(principalID)
			} else {
				slog.Error("FCM send failed", "principal", principalID, "error", err)
			}
			continue
		}
		slog.Debug("FCM notification sent", "principal", principalID, "event", event.Event, "session", event.SessionID)
	}
}

// notificationBody builds a human-readable notification body from the event.
func notificationBody(event events.SessionEvent) string {
	switch event.Event {
	case events.EventSessionNeedsInput:
		return fmt.Sprintf("Session %s needs input", event.SessionID)
	case events.EventSessionCompleted:
		return fmt.Sprintf("Session %s completed", event.SessionID)
	case events.EventSessionExited:
		return fmt.Sprintf("Session %s exited", event.SessionID)
	default:
		return fmt.Sprintf("Session %s: %s", event.SessionID, event.Event)
	}
}

// isUnregistered checks whether the FCM error indicates the device token
// is no longer valid. Firebase Admin SDK wraps errors, so we check both
// the messaging helper and a string match as a fallback.
func isUnregistered(err error) bool {
	if messaging.IsUnregistered(err) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "UNREGISTERED") || strings.Contains(msg, "NOT_FOUND")
}
