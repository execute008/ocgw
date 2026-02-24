package main

import (
	"context"
	"fmt"
)

// Attach connects to a session's PTY stream via WebSocket.
// Full implementation in Task 2.
func Attach(ctx context.Context, gw Gateway, token string, sessionID string) error {
	_ = ctx
	_ = gw
	_ = token
	return fmt.Errorf("attach not yet implemented")
}
