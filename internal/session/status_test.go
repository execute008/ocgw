package session

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestContainsNeedsInputPattern_AllPatterns(t *testing.T) {
	for _, pattern := range needsInputPatterns {
		text := fmt.Sprintf("Some text %s more text", pattern)
		if !containsNeedsInputPattern(text) {
			t.Errorf("containsNeedsInputPattern(%q) = false, want true for pattern %q", text, pattern)
		}
	}
}

func TestContainsNeedsInputPattern_NoMatch(t *testing.T) {
	negatives := []string{
		"Processing files...",
		"Ask anything",
		"opencode v1.2",
		"",
		"Building project successfully",
		"Running tests: 42 passed",
	}
	for _, text := range negatives {
		if containsNeedsInputPattern(text) {
			t.Errorf("containsNeedsInputPattern(%q) = true, want false", text)
		}
	}
}

func TestContainsNeedsInputPattern_CaseSensitive(t *testing.T) {
	// The patterns are case-sensitive as implemented.
	// "Allow" is in the patterns list, but "allow" (lowercase a) should NOT match.
	tests := []struct {
		input string
		want  bool
	}{
		{"Allow", true},   // exact match
		{"allow", false},  // lowercase - should NOT match
		{"ALLOW", false},  // all caps - should NOT match
		{"Deny", true},    // exact match
		{"deny", false},   // lowercase
		{"Yes", true},     // exact match
		{"yes", false},    // lowercase
		{"approve", true}, // "approve" is lowercase in patterns
		{"Approve", false}, // capitalized - should NOT match
	}
	for _, tt := range tests {
		got := containsNeedsInputPattern(tt.input)
		if got != tt.want {
			t.Errorf("containsNeedsInputPattern(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestNeedsInputPatterns_NotEmpty(t *testing.T) {
	if len(needsInputPatterns) < 5 {
		t.Errorf("needsInputPatterns has %d entries, want at least 5", len(needsInputPatterns))
	}
}

func TestNeedsInputPatterns_NoDuplicates(t *testing.T) {
	seen := make(map[string]bool)
	for _, p := range needsInputPatterns {
		if seen[p] {
			t.Errorf("duplicate pattern: %q", p)
		}
		seen[p] = true
	}
}

func TestDetectStatus_Integration(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("requires tmux")
	}

	// Create a temporary socket path in t.TempDir()
	socketPath := filepath.Join(t.TempDir(), "test.sock")
	sessID := "test-detect-status"

	// Create a tmux session with a long-running command (sleep)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "tmux", "-S", socketPath, "new-session", "-d", "-s", sessID, "sleep", "60")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to create tmux session: %v\noutput: %s", err, out)
	}

	// Ensure cleanup
	defer func() {
		killCmd := exec.Command("tmux", "-S", socketPath, "kill-server")
		killCmd.Run()
	}()

	// Give tmux a moment to settle
	time.Sleep(200 * time.Millisecond)

	executor := NewExecutor(socketPath)

	// Session running "sleep" should be StatusRunning
	// (no "Ask anything" or needs_input patterns in sleep output)
	status := DetectStatus(ctx, executor, sessID)
	if status != StatusRunning {
		t.Errorf("DetectStatus for running session = %q, want %q", status, StatusRunning)
	}

	// Kill the session
	killCmd := exec.CommandContext(ctx, "tmux", "-S", socketPath, "kill-session", "-t", sessID)
	if out, err := killCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to kill tmux session: %v\noutput: %s", err, out)
	}

	time.Sleep(200 * time.Millisecond)

	// Session should now be exited (or not found)
	status = DetectStatus(ctx, executor, sessID)
	if status != StatusExited {
		t.Errorf("DetectStatus for killed session = %q, want %q", status, StatusExited)
	}
}

func TestDetectStatus_ExitedOnDisplayMessageError(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("requires tmux binary")
	}

	// Create an Executor with a non-existent socket path.
	// DisplayMessage will fail because no tmux server exists at this socket.
	socketPath := filepath.Join(t.TempDir(), "nonexistent.sock")
	executor := NewExecutor(socketPath)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	status := DetectStatus(ctx, executor, "s-doesnotexist")
	if status != StatusExited {
		t.Errorf("DetectStatus with bad socket = %q, want %q", status, StatusExited)
	}
}
