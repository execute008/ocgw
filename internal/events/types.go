package events

import "time"

// EventType identifies the kind of session event.
type EventType string

const (
	// EventSessionCreated indicates a new session was created.
	EventSessionCreated EventType = "session_created"
	// EventSessionNeedsInput indicates the session is waiting for user input.
	EventSessionNeedsInput EventType = "session_needs_input"
	// EventSessionCompleted indicates the session finished its task (running → idle).
	EventSessionCompleted EventType = "session_completed"
	// EventSessionExited indicates the session process has exited.
	EventSessionExited EventType = "session_exited"
	// EventSessionStatusChanged is a generic status change event.
	EventSessionStatusChanged EventType = "session_status_changed"
)

// SessionEvent is the structured JSON event published to subscribers
// when a session undergoes a state transition.
type SessionEvent struct {
	Event          EventType `json:"event"`
	SessionID      string    `json:"session_id"`
	Timestamp      time.Time `json:"timestamp"`
	PreviousStatus string    `json:"previous_status,omitempty"`
	CurrentStatus  string    `json:"current_status"`
}
