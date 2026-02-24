package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/coder/websocket"
	"golang.org/x/term"
)

// tmuxSocketPath is the well-known tmux shared socket used by the gateway.
const tmuxSocketPath = "/run/tmux-shared/opencode.sock"

// Attach connects to a session. If running on the same machine as the gateway
// (tmux socket exists), it execs directly into tmux for a native terminal
// experience. Otherwise, it falls back to the WebSocket PTY bridge.
func Attach(ctx context.Context, gw Gateway, token string, sessionID string) error {
	// Try local tmux attach first — much better experience than WS bridge.
	if canLocalAttach(sessionID) {
		return localAttach(sessionID)
	}
	return wsAttach(ctx, gw, token, sessionID)
}

// canLocalAttach checks if we can attach directly via tmux (same machine).
func canLocalAttach(sessionID string) bool {
	// Check if the tmux socket exists and we can reach the session.
	cmd := exec.Command("tmux", "-S", tmuxSocketPath, "has-session", "-t", sessionID)
	return cmd.Run() == nil
}

// localAttach runs tmux attach-session as a child process with full stdio.
// Using exec.Command (not syscall.Exec) so ocgwctl retains control and the
// user gets their shell back after detaching (Ctrl+B, D).
func localAttach(sessionID string) error {
	fmt.Fprintf(os.Stderr, "Attaching via tmux (local)... (detach: Ctrl+], D)\n")

	cmd := exec.Command("tmux", "-S", tmuxSocketPath, "attach-session", "-t", sessionID)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tmux attach: %w", err)
	}
	return nil
}

// wsAttach connects to a session's PTY stream via WebSocket in raw terminal
// mode. Used when connecting from a remote Tailscale device where local tmux
// access isn't available.
func wsAttach(ctx context.Context, gw Gateway, token string, sessionID string) error {
	url := fmt.Sprintf("ws://%s:%d/sessions/%s/stream", gw.IP, gw.Port, sessionID)

	fmt.Fprintf(os.Stderr, "Attaching via WebSocket (remote)...\n")

	// Use context.Background() for the WS connection — it must outlive signal handling.
	dialCtx := context.Background()
	c, _, err := websocket.Dial(dialCtx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": {"Bearer " + token},
		},
	})
	if err != nil {
		return fmt.Errorf("connecting to session %s: %w", sessionID, err)
	}
	defer c.CloseNow()

	// Disable read limit — PTY output can be large.
	c.SetReadLimit(-1)

	// Put stdin into raw mode for direct terminal passthrough.
	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("setting raw terminal mode: %w", err)
	}
	defer term.Restore(fd, oldState)

	// Create a cancellable context for the pump loops.
	pumpCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Send initial resize frame.
	if cols, rows, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		sendResize(pumpCtx, c, cols, rows)
	}

	// SIGWINCH handler — sends resize frames on terminal size changes.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)

	go func() {
		for {
			select {
			case <-sigCh:
				if cols, rows, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
					sendResize(pumpCtx, c, cols, rows)
				}
			case <-pumpCtx.Done():
				return
			}
		}
	}()

	// done channel signals when either pump exits.
	done := make(chan struct{})

	// Write pump: WS → stdout (runs in goroutine).
	go func() {
		defer close(done) // signal main goroutine to exit
		defer cancel()
		for {
			typ, data, err := c.Read(pumpCtx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				os.Stdout.Write(data)
			}
			// Text frames (JSON events) are silently ignored.
		}
	}()

	// Read pump: stdin → WS (runs in goroutine).
	// os.Stdin.Read is a blocking syscall that ignores context cancellation.
	// When the WS closes (write pump exits), we close the WS connection which
	// causes stdin writes to fail, and the goroutine exits on its own.
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				msg := controlMsg{
					Type: "input",
					Data: string(buf[:n]),
				}
				data, _ := json.Marshal(msg)
				if wErr := c.Write(pumpCtx, websocket.MessageText, data); wErr != nil {
					cancel()
					return
				}
			}
			if err != nil {
				// EOF (Ctrl+D) or read error — detach cleanly.
				cancel()
				return
			}
		}
	}()

	// Wait for write pump to finish (WS closed or error).
	<-done

	// Clean shutdown.
	c.Close(websocket.StatusNormalClosure, "detached")
	return nil
}

// controlMsg is the JSON structure for client-to-server control messages.
type controlMsg struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// sendResize sends a resize control message to the gateway.
func sendResize(ctx context.Context, c *websocket.Conn, cols, rows int) {
	msg := controlMsg{
		Type: "resize",
		Cols: cols,
		Rows: rows,
	}
	data, _ := json.Marshal(msg)
	c.Write(ctx, websocket.MessageText, data)
}
