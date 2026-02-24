package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/coder/websocket"
	"golang.org/x/term"
)

// Attach connects to a session's PTY stream via WebSocket in raw terminal mode.
// It sends an initial resize frame, handles SIGWINCH for terminal resize,
// and pumps stdin→WS and WS→stdout bidirectionally. Ctrl+D or WS close
// detaches cleanly, always restoring terminal state.
func Attach(ctx context.Context, gw Gateway, token string, sessionID string) error {
	url := fmt.Sprintf("ws://%s:%d/sessions/%s/stream", gw.IP, gw.Port, sessionID)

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

	// Write pump: WS → stdout (runs in goroutine).
	go func() {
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

	// Read pump: stdin → WS (runs in main goroutine context).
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
				break
			}
		}
		if err != nil {
			// EOF (Ctrl+D) or read error — detach cleanly.
			break
		}
	}

	// Clean shutdown.
	c.Close(websocket.StatusNormalClosure, "detached")
	cancel()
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
