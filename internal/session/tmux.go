package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Executor wraps all tmux command execution, ensuring every invocation
// uses the shared socket path (-S) and a context timeout.
// ALL tmux interactions MUST go through this type — never construct
// tmux commands elsewhere.
type Executor struct {
	socketPath string
}

// NewExecutor creates a tmux Executor bound to the given socket path.
// The socket path comes from config (never hardcoded).
func NewExecutor(socketPath string) *Executor {
	return &Executor{socketPath: socketPath}
}

// run executes a tmux command with -S socketPath prepended to the args.
// It uses exec.CommandContext to ensure commands respect context deadlines.
// Returns trimmed stdout+stderr output.
func (e *Executor) run(ctx context.Context, args ...string) (string, error) {
	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "-S", e.socketPath)
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, "tmux", fullArgs...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// CreateSession creates a new tmux session running opencode in the given
// working directory. It sets remain-on-exit so exited sessions stay
// detectable, then polls capture-pane for the opencode startup indicator.
//
// The session gets a fixed terminal size of 120x40 to ensure consistent
// capture-pane output regardless of the controlling terminal.
func (e *Executor) CreateSession(ctx context.Context, id, workdir string) error {
	// Create the tmux session with opencode as the shell command.
	_, err := e.run(ctx,
		"new-session", "-d",
		"-s", id,
		"-c", workdir,
		"-x", "120", "-y", "40",
		"opencode",
	)
	if err != nil {
		return fmt.Errorf("tmux new-session: %w", err)
	}

	// CRITICAL: Set remain-on-exit so exited sessions remain detectable.
	// Without this, tmux destroys the session when opencode exits,
	// making "exited" status undetectable (RESEARCH.md Pitfall 1).
	_, err = e.run(ctx, "set-option", "-t", id, "remain-on-exit", "on")
	if err != nil {
		return fmt.Errorf("tmux set-option remain-on-exit: %w", err)
	}

	// Poll for startup confirmation: wait for opencode to render its TUI.
	// opencode 1.2.10 shows "Ask anything" when idle and ready.
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(10 * time.Second)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return fmt.Errorf("opencode startup timeout after 10s")
		case <-ticker.C:
			out, captureErr := e.run(ctx, "capture-pane", "-t", id, "-p")
			if captureErr != nil {
				continue // pane may not be ready yet
			}
			if strings.Contains(out, "Ask anything") {
				return nil // startup confirmed
			}
		}
	}
}

// KillSession terminates a tmux session. It is idempotent — if the session
// is already dead or doesn't exist, it returns nil (not an error).
// Per user decision: DELETE /sessions/{id} returns 200 even if already exited.
func (e *Executor) KillSession(ctx context.Context, id string) error {
	_, err := e.run(ctx, "kill-session", "-t", id)
	if err != nil {
		// Session already dead or doesn't exist — that's fine (idempotent).
		return nil
	}
	return nil
}

// HasSession checks whether a tmux session with the given ID exists.
// Returns true if the session exists (exit code 0), false otherwise.
func (e *Executor) HasSession(ctx context.Context, id string) bool {
	_, err := e.run(ctx, "has-session", "-t", id)
	return err == nil
}

// ListSessions returns the names of all gateway-managed tmux sessions
// (those with the "s-" prefix). Non-gateway sessions (e.g. "init") are
// filtered out.
func (e *Executor) ListSessions(ctx context.Context) ([]string, error) {
	out, err := e.run(ctx, "list-sessions", "-F", "#{session_name}")
	if err != nil {
		// No sessions or tmux not running — return empty list, not error.
		return nil, nil
	}

	var sessions []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "s-") {
			sessions = append(sessions, line)
		}
	}
	return sessions, nil
}

// EnsureSocketPermissions sets the tmux socket to mode 0660 so both
// the gateway user and the ocgateway group can access it.
// tmux 3.6a resets the socket to 0600 on every server start, so this
// must be called after ensuring the tmux server is up (Phase 1 finding).
func (e *Executor) EnsureSocketPermissions() error {
	return os.Chmod(e.socketPath, 0660)
}

// CapturePaneOutput captures the visible content of a session's pane.
// Used for status detection (idle/running/needs_input) by pattern matching.
func (e *Executor) CapturePaneOutput(ctx context.Context, id string) (string, error) {
	return e.run(ctx, "capture-pane", "-t", id, "-p")
}

// DisplayMessage runs tmux display-message with a format string against
// a session. Used primarily for querying pane variables like #{pane_dead}.
func (e *Executor) DisplayMessage(ctx context.Context, id, format string) (string, error) {
	return e.run(ctx, "display-message", "-t", id, "-p", format)
}

// GetPaneTTY returns the PTY device path (e.g., /dev/pts/6) for a session's
// pane. It wraps DisplayMessage with #{pane_tty} and validates that the
// result looks like a valid PTY path.
func (e *Executor) GetPaneTTY(ctx context.Context, id string) (string, error) {
	tty, err := e.DisplayMessage(ctx, id, "#{pane_tty}")
	if err != nil {
		return "", fmt.Errorf("get pane tty: %w", err)
	}
	if !strings.HasPrefix(tty, "/dev/pts/") {
		return "", fmt.Errorf("unexpected pane tty path: %q (expected /dev/pts/... prefix)", tty)
	}
	return tty, nil
}

// SendKeys sends literal keystrokes to a session's pane via tmux send-keys.
// The -l flag is CRITICAL — it sends keys as literal characters, not tmux
// key names. The -- prevents data starting with "-" from being interpreted
// as flags.
func (e *Executor) SendKeys(ctx context.Context, id string, keys string) error {
	_, err := e.run(ctx, "send-keys", "-l", "-t", id, "--", keys)
	if err != nil {
		return fmt.Errorf("send-keys: %w", err)
	}
	return nil
}

// ResizePane sets the absolute dimensions of a session's pane.
// cols and rows must both be positive; invalid dimensions return an error
// without calling tmux.
func (e *Executor) ResizePane(ctx context.Context, id string, cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("invalid pane dimensions: cols=%d, rows=%d (both must be > 0)", cols, rows)
	}
	_, err := e.run(ctx, "resize-pane", "-t", id, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
	if err != nil {
		return fmt.Errorf("resize-pane: %w", err)
	}
	return nil
}
