package session

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// Status represents the current state of an opencode session.
type Status string

const (
	// StatusRunning indicates the session process is actively working.
	StatusRunning Status = "running"
	// StatusIdle indicates opencode is waiting for user input ("Ask anything").
	StatusIdle Status = "idle"
	// StatusNeedsInput indicates opencode is waiting for a user decision
	// (e.g., permission prompt, confirmation dialog).
	StatusNeedsInput Status = "needs_input"
	// StatusExited indicates the session process has exited.
	StatusExited Status = "exited"
)

// Session holds immutable metadata about an opencode session.
// Status is NOT stored here — it is always queried from tmux on demand.
type Session struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Workdir   string    `json:"workdir"`
	CreatedAt time.Time `json:"created_at"`
}

// SessionWithStatus is the API response shape, embedding Session metadata
// with the current status detected from tmux.
type SessionWithStatus struct {
	Session
	Status Status `json:"status"`
}

// GenerateID produces a new session ID in the format "s-" + 6 hex characters
// using cryptographically secure random bytes.
// Example output: "s-a1b2c3"
func GenerateID() (string, error) {
	b := make([]byte, 3) // 3 bytes = 6 hex chars
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating session ID: %w", err)
	}
	return "s-" + hex.EncodeToString(b), nil
}
