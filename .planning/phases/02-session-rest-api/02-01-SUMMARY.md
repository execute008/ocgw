---
phase: 02-session-rest-api
plan: 01
subsystem: session
tags: [tmux, session-management, registry, status-detection, crypto-rand]

# Dependency graph
requires:
  - phase: 01-foundation
    provides: config.go with SocketPath, daemon skeleton, auth middleware
provides:
  - Session type with JSON tags matching API response shape
  - Thread-safe Registry with atomic AddIfUnderLimit for max sessions enforcement
  - tmux Executor with -S socket path for all commands
  - Status detection pipeline (pane_dead + capture-pane text matching)
  - Config extended with MaxSessions (default 10)
affects: [02-02 session HTTP handlers, 03 PTY streaming, 06 integration hardening]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Centralized tmux Executor with run() helper that prepends -S socketPath"
    - "RWMutex-protected Registry with atomic check-and-insert for concurrency safety"
    - "Two-phase status detection: pane_dead then capture-pane text matching"
    - "remain-on-exit on for all sessions to keep exited sessions detectable"

key-files:
  created:
    - internal/session/session.go
    - internal/session/registry.go
    - internal/session/tmux.go
    - internal/session/status.go
  modified:
    - internal/config/config.go
    - config.toml.example

key-decisions:
  - "needsInputPatterns as a string slice for extensibility — patterns can be refined in Phase 4 with structured event parsing"
  - "KillSession returns nil on already-dead sessions for idempotent DELETE semantics"
  - "ListSessions filters to s- prefix to skip non-gateway tmux sessions"

patterns-established:
  - "Executor.run() pattern: all tmux commands flow through a single method that enforces -S socketPath and exec.CommandContext"
  - "Status is never cached in the registry — always queried fresh from tmux per CONTEXT.md decision"
  - "AddIfUnderLimit holds write lock across count check + insertion to prevent race condition"

requirements-completed: [SESS-01, SESS-02, SESS-05]

# Metrics
duration: 2min
completed: 2026-02-24
---

# Phase 2 Plan 01: Session Domain Package Summary

**Session type with s-XXXXXX ID generation, thread-safe registry with atomic capacity enforcement, tmux executor using -S socket path, and 4-state status detection via pane_dead + capture-pane pipeline**

## Performance

- **Duration:** 2 min
- **Started:** 2026-02-24T02:16:54Z
- **Completed:** 2026-02-24T02:19:13Z
- **Tasks:** 2
- **Files modified:** 6

## Accomplishments
- Session type with ID generation (s- + 6 hex chars via crypto/rand) and SessionWithStatus API shape
- Thread-safe Registry with RWMutex CRUD and atomic AddIfUnderLimit preventing concurrent create race
- tmux Executor centralizing all tmux commands through run() with -S socketPath and context timeout
- Status detection pipeline: pane_dead check → capture-pane text matching for running/idle/needs_input/exited
- Config extended with MaxSessions field (default 10) and config.toml.example updated

## Task Commits

Each task was committed atomically:

1. **Task 1: Session type, ID generation, and in-memory registry** - `d2d455c` (feat)
2. **Task 2: tmux command executor, status detection, and config extension** - `7bd7164` (feat)

## Files Created/Modified
- `internal/session/session.go` - Session struct, Status constants, SessionWithStatus, GenerateID()
- `internal/session/registry.go` - Thread-safe Registry with Add/Get/Remove/List/Count/AddIfUnderLimit
- `internal/session/tmux.go` - Executor wrapping all tmux commands via -S socket path with context timeout
- `internal/session/status.go` - DetectStatus with 2-phase pane_dead + capture-pane pipeline
- `internal/config/config.go` - Added MaxSessions field with default 10
- `config.toml.example` - Added max_sessions setting with documentation

## Decisions Made
- Used string slice for needsInputPatterns to allow easy extension when Phase 4 adds structured event parsing
- KillSession returns nil on already-dead sessions to support idempotent DELETE semantics
- ListSessions filters output to s- prefix to cleanly separate gateway sessions from any other tmux sessions

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered
None

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Session domain package complete with all types, registry, executor, and status detection
- Ready for Plan 02 (HTTP handlers) which will import these types and wire them to chi routes
- All patterns established: Executor.run() for tmux commands, Registry for session tracking, DetectStatus for status queries

## Self-Check: PASSED

All 6 created/modified files verified on disk. Both task commits (d2d455c, 7bd7164) verified in git history.

---
*Phase: 02-session-rest-api*
*Completed: 2026-02-24*
