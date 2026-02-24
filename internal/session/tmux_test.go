package session

import (
	"context"
	"testing"
)

// These tests validate parameter checking in Executor methods
// WITHOUT requiring tmux to be installed. They test the validation
// logic that runs before any tmux command execution.

func TestResizePane_InvalidDimensions(t *testing.T) {
	exec := NewExecutor("/nonexistent/socket")
	ctx := context.Background()

	tests := []struct {
		name string
		cols int
		rows int
	}{
		{"zero cols", 0, 40},
		{"negative cols", -1, 40},
		{"zero rows", 120, 0},
		{"negative rows", 120, -1},
		{"both zero", 0, 0},
		{"both negative", -5, -10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := exec.ResizePane(ctx, "s-test123", tt.cols, tt.rows)
			if err == nil {
				t.Errorf("ResizePane(cols=%d, rows=%d) should have returned error", tt.cols, tt.rows)
			}
		})
	}
}

func TestResizePane_ValidDimensions_RequiresTmux(t *testing.T) {
	// This test verifies that valid dimensions pass validation and
	// proceed to tmux execution (which will fail without tmux installed).
	exec := NewExecutor("/nonexistent/socket")
	ctx := context.Background()

	err := exec.ResizePane(ctx, "s-test123", 120, 40)
	if err == nil {
		t.Error("ResizePane should fail (tmux not available), but no error returned")
	}
	// The error should be from tmux execution, not from validation.
	// If it contained "invalid pane dimensions", the validation is wrong.
	errStr := err.Error()
	if contains(errStr, "invalid pane dimensions") {
		t.Errorf("valid dimensions (120, 40) should pass validation, but got validation error: %v", err)
	}
}

func TestSendKeys_RequiresTmux(t *testing.T) {
	// SendKeys doesn't have parameter validation (any string is valid),
	// so we just verify it attempts to call tmux and fails appropriately.
	exec := NewExecutor("/nonexistent/socket")
	ctx := context.Background()

	err := exec.SendKeys(ctx, "s-test123", "hello\n")
	if err == nil {
		t.Error("SendKeys should fail (tmux not available), but no error returned")
	}
}

func TestGetPaneTTY_RequiresTmux(t *testing.T) {
	// GetPaneTTY wraps DisplayMessage which calls tmux.
	// Without tmux, it should fail at the tmux call level.
	exec := NewExecutor("/nonexistent/socket")
	ctx := context.Background()

	_, err := exec.GetPaneTTY(ctx, "s-test123")
	if err == nil {
		t.Error("GetPaneTTY should fail (tmux not available), but no error returned")
	}
}

// contains checks if s contains substr (stdlib only, no strings import needed for tests).
func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
