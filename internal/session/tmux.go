package session

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Executor wraps all tmux command execution, ensuring every invocation
// uses the shared socket path (-S) and a context timeout.
// ALL tmux interactions MUST go through this type — never construct
// tmux commands elsewhere.
type Executor struct {
	socketPath  string
	accessUsers []string // users to grant server-access after server (re)start
}

// NewExecutor creates a tmux Executor bound to the given socket path.
// The socket path comes from config (never hardcoded).
func NewExecutor(socketPath string) *Executor {
	return &Executor{socketPath: socketPath}
}

// SetAccessUsers configures the list of users that should be granted
// tmux server-access. These are applied at startup and re-applied after
// every new-session (which may bootstrap a fresh tmux server, resetting
// the socket to 0600 and wiping the access list).
func (e *Executor) SetAccessUsers(users []string) {
	e.accessUsers = users
}

// run executes a tmux command with -S socketPath prepended to the args.
// It uses exec.CommandContext to ensure commands respect context deadlines.
// Returns trimmed stdout+stderr output. On failure, the error includes
// the tmux output for debuggability (tmux often prints the real reason
// to stderr, e.g. "Permission denied" or "session not found").
func (e *Executor) run(ctx context.Context, args ...string) (string, error) {
	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "-S", e.socketPath)
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, "tmux", fullArgs...)
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil && trimmed != "" {
		return trimmed, fmt.Errorf("%w: %s", err, trimmed)
	}
	return trimmed, err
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

	// CRITICAL: Re-apply socket permissions and access list after new-session.
	// If this was the first session, tmux just bootstrapped a fresh server
	// which resets the socket to 0600 and wipes the access list. This must
	// happen before any other user tries to connect.
	e.ensureServerAccess(ctx)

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

// ensureServerAccess re-applies socket permissions (0660) and grants
// server-access to all configured users. Called after every new-session
// because tmux resets the socket to 0600 and wipes the access list
// whenever it bootstraps a fresh server. Best-effort: errors are logged
// but not returned since the session itself was created successfully.
func (e *Executor) ensureServerAccess(ctx context.Context) {
	// chmod 660 so group members can connect to the socket.
	if err := os.Chmod(e.socketPath, 0660); err != nil {
		slog.Warn("failed to chmod tmux socket after session create", "path", e.socketPath, "error", err)
	}
	// Grant server-access to each configured user.
	for _, user := range e.accessUsers {
		if _, err := e.run(ctx, "server-access", "-a", user); err != nil {
			slog.Warn("failed to grant tmux server-access after session create", "user", user, "error", err)
		}
	}
}

// uidFromFileInfo extracts the numeric UID from os.FileInfo using the
// underlying syscall stat. Returns -1 if the platform doesn't support it.
func uidFromFileInfo(fi os.FileInfo) int {
	if stat, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(stat.Uid)
	}
	return -1
}

// EnsureSocketPermissions sets the tmux socket to mode 0660 so both
// the gateway user and the ocgateway group can access it.
// tmux 3.6a resets the socket to 0600 on every server start, so this
// must be called after ensuring the tmux server is up (Phase 1 finding).
//
// Returns a descriptive error if the socket exists but is owned by a
// different user (chmod will fail with EPERM in that case). The caller
// should treat this as fatal — the gateway cannot operate without socket
// access.
func (e *Executor) EnsureSocketPermissions() error {
	fi, statErr := os.Stat(e.socketPath)
	if statErr != nil {
		// Socket doesn't exist yet — not an error at startup, tmux server
		// may not be running. Caller should log a warning and continue.
		return statErr
	}

	if err := os.Chmod(e.socketPath, 0660); err != nil {
		// chmod fails when current user doesn't own the file.
		// Provide an actionable error with the actual file owner.
		return fmt.Errorf(
			"chmod %s: %w (file mode: %s, owner uid: %d; "+
				"the gateway process must own the socket or run as root — "+
				"fix with: sudo chmod 660 %s)",
			e.socketPath, err, fi.Mode(), uidFromFileInfo(fi), e.socketPath,
		)
	}
	return nil
}

// GrantAccess grants a user access to the tmux server via `server-access -a`.
// tmux 3.6a maintains an access list — only the server owner and root can
// connect by default. Other users (e.g. openclaw) must be explicitly added.
// This is idempotent: granting access to a user who already has it is a no-op.
func (e *Executor) GrantAccess(ctx context.Context, user string) error {
	_, err := e.run(ctx, "server-access", "-a", user)
	if err != nil {
		return fmt.Errorf("grant tmux access to %s: %w", user, err)
	}
	return nil
}

// ConfigurePrefix sets the tmux prefix key for the shared server.
// Uses Ctrl+] (C-]) instead of the default Ctrl+B because opencode's TUI
// captures Ctrl+B, making tmux detach impossible. Ctrl+] is rare enough
// that no TUI app intercepts it.
func (e *Executor) ConfigurePrefix(ctx context.Context) error {
	if _, err := e.run(ctx, "set-option", "-g", "prefix", "C-]"); err != nil {
		return fmt.Errorf("set prefix: %w", err)
	}
	if _, err := e.run(ctx, "unbind-key", "C-b"); err != nil {
		return fmt.Errorf("unbind C-b: %w", err)
	}
	if _, err := e.run(ctx, "bind-key", "C-]", "send-prefix"); err != nil {
		return fmt.Errorf("bind send-prefix: %w", err)
	}
	return nil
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
