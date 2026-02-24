package session

import (
	"context"
	"strings"
)

// needsInputPatterns are text fragments that appear in opencode's TUI
// when it is waiting for an explicit user decision (permission prompts,
// confirmation dialogs, tool approval). These are checked against
// capture-pane output to distinguish "needs_input" from "running".
var needsInputPatterns = []string{
	"Allow",
	"Deny",
	"Yes",
	"No",
	"[Y/n]",
	"[y/N]",
	"approve",
	"reject",
	"confirm",
	"permission",
}

// DetectStatus determines the current status of a session by inspecting
// tmux. It uses a two-phase pipeline:
//
//  1. Check #{pane_dead} via display-message — if the pane process exited,
//     return StatusExited immediately.
//  2. Capture the pane output and pattern-match for idle/needs_input/running.
//
// Status is never cached — it is always determined fresh from tmux on
// each request (per user decision in CONTEXT.md).
func DetectStatus(ctx context.Context, exec *Executor, sessionID string) Status {
	// Phase 1: Check if the pane process has exited.
	out, err := exec.DisplayMessage(ctx, sessionID, "#{pane_dead}")
	if err != nil {
		// Session doesn't exist in tmux at all.
		return StatusExited
	}
	if strings.TrimSpace(out) == "1" {
		return StatusExited
	}

	// Phase 2: Capture pane output for text-based status detection.
	paneOut, err := exec.CapturePaneOutput(ctx, sessionID)
	if err != nil {
		// Can't read pane but it's alive — conservative fallback.
		return StatusRunning
	}

	// Check for opencode idle state: "Ask anything" prompt visible.
	if strings.Contains(paneOut, "Ask anything") {
		return StatusIdle
	}

	// Check for needs_input patterns (permission prompts, confirmations).
	if containsNeedsInputPattern(paneOut) {
		return StatusNeedsInput
	}

	// Default: process is alive and working.
	return StatusRunning
}

// containsNeedsInputPattern checks whether the pane output contains any
// known pattern indicating opencode is waiting for user input/decision.
func containsNeedsInputPattern(paneOutput string) bool {
	for _, pattern := range needsInputPatterns {
		if strings.Contains(paneOutput, pattern) {
			return true
		}
	}
	return false
}
