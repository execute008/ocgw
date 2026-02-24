package handler

import (
	"context"

	"github.com/execute008/ocgw/internal/session"
)

// TmuxOperator is the subset of session.Executor that SessionHandler needs.
// Defined here so the handler package can be tested without tmux.
type TmuxOperator interface {
	CreateSession(ctx context.Context, id, workdir string) error
	KillSession(ctx context.Context, id string) error
}

// StatusDetector abstracts status detection for testability.
// The production implementation calls session.DetectStatus.
type StatusDetector func(ctx context.Context, sessionID string) session.Status
