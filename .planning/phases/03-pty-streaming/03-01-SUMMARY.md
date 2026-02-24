---
phase: 03-pty-streaming
plan: 01
subsystem: pty
tags: [tmux, pty, fan-out, streaming, goroutine]

# Dependency graph
requires:
  - phase: 02-session-api
    provides: "Executor type with run() method, session CRUD"
provides:
  - "Streamer: per-session PTY reader with fan-out broadcast to subscribers"
  - "Subscriber: buffered channel consumer with slow-client eviction"
  - "Executor.GetPaneTTY: PTY device path discovery with /dev/pts/ validation"
  - "Executor.SendKeys: literal keystroke forwarding via tmux send-keys -l"
  - "Executor.ResizePane: pane dimension control with positive-value validation"
affects: [03-02-PLAN, 03-03-PLAN]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Non-blocking fan-out: select/default with closeSlow callback for slow subscriber eviction"
    - "Buffer copy before broadcast to prevent data race on reused read buffer"
    - "Context-driven goroutine lifecycle for PTY reader cancellation"

key-files:
  created:
    - internal/pty/streamer.go
    - internal/pty/subscriber.go
  modified:
    - internal/session/tmux.go

key-decisions:
  - "ErrAlreadyRunning as sentinel error type for Start() guard"
  - "256-slot subscriber channel buffer (~1MB max per client)"

patterns-established:
  - "PTY fan-out: Streamer.broadcast with non-blocking send + closeSlow"
  - "PTY read loop: 4KB buffer, copy before broadcast, context-aware shutdown"

requirements-completed: [TERM-01, TERM-02, TERM-03, SESS-03]

# Metrics
duration: 2min
completed: 2026-02-24
---

# Phase 3 Plan 1: PTY Streaming Infrastructure Summary

**Per-session PTY Streamer with non-blocking fan-out to subscriber channels, plus tmux Executor extensions for literal keystroke input, pane resize, and PTY device discovery**

## Performance

- **Duration:** 2 min
- **Started:** 2026-02-24T12:03:53Z
- **Completed:** 2026-02-24T12:05:43Z
- **Tasks:** 2
- **Files modified:** 3

## Accomplishments
- Extended tmux Executor with GetPaneTTY (validates /dev/pts/ prefix), SendKeys (-l literal mode with -- flag injection guard), and ResizePane (positive dimension validation)
- Created internal/pty package with Streamer (goroutine-based PTY reader, fan-out broadcast) and Subscriber (256-slot buffered channel, closeSlow eviction callback)
- Non-blocking fan-out prevents Pitfall 2 (slow client deadlock) — slow subscribers are evicted via goroutine-spawned closeSlow
- Buffer copy in readLoop prevents Pitfall 3 (data race on reused read buffer)

## Task Commits

Each task was committed atomically:

1. **Task 1: Extend tmux Executor with SendKeys, ResizePane, GetPaneTTY** - `1ab1ac9` (feat)
2. **Task 2: Create PTY streamer with fan-out subscriber pattern** - `46cb440` (feat)

## Files Created/Modified
- `internal/session/tmux.go` - Added GetPaneTTY, SendKeys, ResizePane methods to Executor
- `internal/pty/streamer.go` - Per-session PTY reader goroutine with fan-out broadcast to subscribers
- `internal/pty/subscriber.go` - Subscriber type with 256-slot buffered channel and closeSlow callback

## Decisions Made
- Used sentinel error type (ErrAlreadyRunning) for Start() idempotency guard rather than a simple error variable — allows callers to use errors.Is()
- Set subscriber channel buffer to 256 (256 × ~4KB = ~1MB max buffered per client per RESEARCH.md recommendation)
- Context-driven readLoop shutdown — cancel propagates from Stop() through context, readLoop closes the file descriptor on exit

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered
None

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- PTY streaming infrastructure complete, ready for Plan 02 (WebSocket upgrade handler, read/write loops)
- Streamer + Subscriber are the foundation for WebSocket binary frame delivery
- Executor extensions (SendKeys, ResizePane, GetPaneTTY) are ready for WebSocket control message dispatch

## Self-Check: PASSED

All created files verified on disk. All commit hashes verified in git log.

---
*Phase: 03-pty-streaming*
*Completed: 2026-02-24*
