---
phase: 03-pty-streaming
plan: 02
subsystem: api
tags: [websocket, pty, streaming, chi, coder-websocket]

# Dependency graph
requires:
  - phase: 03-pty-streaming
    provides: "Streamer/Subscriber fan-out, Executor.SendKeys/ResizePane/GetPaneTTY"
provides:
  - "WebSocket endpoint WS /sessions/{id}/stream with binary PTY output"
  - "JSON input/resize control message dispatch over WebSocket"
  - "Per-session streamer lifecycle management with shutdown cleanup"
  - "StreamOperator, PTYStreamerManager, PTYSubscription interfaces"
affects: [03-03-PLAN, 04-events]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Fresh context.Background() after WebSocket Accept (never r.Context())"
    - "Dual goroutine read/write loops with shared context cancellation"
    - "streamerSession adapter bridging pty.Streamer to handler.PTYSubscription interface"

key-files:
  created:
    - internal/handler/stream.go
  modified:
    - internal/handler/deps.go
    - cmd/gateway/main.go

key-decisions:
  - "PTYSubscription interface abstracts Subscriber creation from handler"
  - "streamerManager in main.go acts as PTYStreamerManager with lazy creation"
  - "PermAttachSession guards WebSocket upgrade; PermSendInput checked inside handler for input only"

patterns-established:
  - "WebSocket handler pattern: pre-upgrade validation, fresh context, dual loops"
  - "Interface adapter pattern: streamerSession bridges pty.Streamer to handler interface"

requirements-completed: [TERM-01, TERM-02, TERM-03, SESS-03]

# Metrics
duration: 2min
completed: 2026-02-24
---

# Phase 3 Plan 2: WebSocket Stream Handler Summary

**WebSocket upgrade handler at /sessions/{id}/stream with binary PTY output streaming, JSON input/resize dispatch, PermSendInput enforcement, and per-session streamer lifecycle management**

## Performance

- **Duration:** 2 min
- **Started:** 2026-02-24T12:08:23Z
- **Completed:** 2026-02-24T12:10:45Z
- **Tasks:** 2
- **Files modified:** 3

## Accomplishments
- Created StreamHandler with HandleStream method implementing WS /sessions/{id}/stream with fresh context.Background() after Accept
- Added StreamOperator, PTYStreamerManager, PTYSubscription interfaces to deps.go for testable handler isolation
- Wired WebSocket route in gateway main.go with PermAttachSession guard and streamer lifecycle management
- Input messages check PermSendInput before forwarding — openclaw can attach (read) but cannot send input

## Task Commits

Each task was committed atomically:

1. **Task 1: Create WebSocket stream handler with dual read/write loops** - `49b583b` (feat)
2. **Task 2: Wire WebSocket route and streamer lifecycle in gateway main** - `b52004c` (feat)

## Files Created/Modified
- `internal/handler/stream.go` - WebSocket upgrade handler with dual read/write loops, controlMessage parsing, PermSendInput check
- `internal/handler/deps.go` - Added StreamOperator, PTYStreamerManager, PTYSubscription interfaces
- `cmd/gateway/main.go` - streamerManager + streamerSession adapter, /sessions/{id}/stream route, shutdown cleanup

## Decisions Made
- PTYSubscription interface abstracts pty.Subscriber creation — handler never imports pty package directly
- streamerManager lives in main.go (not a separate package) — follows existing DI pattern of constructing dependencies in main
- PermAttachSession guards WebSocket upgrade (both human and openclaw can connect), PermSendInput checked inside handler for input messages only — matches the security model where openclaw can observe but not control

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered
None

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- WebSocket streaming pipeline fully wired: tmux PTY -> Streamer -> Subscriber -> WebSocket -> client
- Ready for Plan 03 (integration tests / end-to-end verification)
- All Executor methods (SendKeys, ResizePane, GetPaneTTY) accessible via WebSocket control messages

## Self-Check: PASSED

All created files verified on disk. All commit hashes verified in git log.

---
*Phase: 03-pty-streaming*
*Completed: 2026-02-24*
