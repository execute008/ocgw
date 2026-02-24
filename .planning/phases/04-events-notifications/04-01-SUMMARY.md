---
phase: 04-events-notifications
plan: 01
subsystem: events
tags: [websocket, pubsub, event-bus, session-analyzer, real-time]

# Dependency graph
requires:
  - phase: 03-pty-streaming
    provides: "WebSocket patterns (coder/websocket, fresh context, read drain), session registry, status detection"
provides:
  - "In-process pub/sub event bus (events.Bus) with non-blocking fan-out"
  - "Session status analyzer (events.Analyzer) with configurable polling interval"
  - "WebSocket event endpoint at /sessions/{id}/events delivering filtered JSON events"
  - "EventSubscriber interface for handler-level abstraction"
affects: [04-events-notifications, 05-flutter-mobile-client]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Non-blocking event fan-out via select/default (same pattern as PTY)"
    - "Polling-based status transition detection with last-status map"
    - "Consumer-side EventSubscriber interface in handler package"

key-files:
  created:
    - internal/events/types.go
    - internal/events/bus.go
    - internal/events/analyzer.go
    - internal/handler/events.go
  modified:
    - internal/handler/deps.go
    - cmd/gateway/main.go

key-decisions:
  - "Used List() instead of All() for SessionLister interface — matches actual Registry.List() method"
  - "Event bus channel capacity 64 (vs 256 for PTY) — events are smaller and less frequent"
  - "Analyzer skips first-seen sessions (no event on initial discovery, only on transitions)"

patterns-established:
  - "EventSubscriber interface pattern: bus abstraction consumed in handler package"
  - "Analyzer polling pattern: tick → list sessions → detect status → compare → publish"

requirements-completed: [EVNT-01]

# Metrics
duration: 2min
completed: 2026-02-24
---

# Phase 4 Plan 1: Event Domain Infrastructure Summary

**In-process pub/sub event bus with polling-based session analyzer and WebSocket /sessions/{id}/events endpoint delivering filtered JSON events to connected clients**

## Performance

- **Duration:** 2 min
- **Started:** 2026-02-24T12:47:07Z
- **Completed:** 2026-02-24T12:49:41Z
- **Tasks:** 2
- **Files modified:** 6

## Accomplishments
- Event domain package with EventType constants, SessionEvent struct, and non-blocking Bus
- Session status Analyzer that polls on configurable interval and publishes transition events
- WebSocket event handler delivering per-session filtered JSON events via coder/websocket
- Full gateway wiring: bus creation, analyzer lifecycle, event route, shutdown ordering

## Task Commits

Each task was committed atomically:

1. **Task 1: Create event domain package** - `7e67a15` (feat)
2. **Task 2: Wire WebSocket event handler and gateway** - `c7f5ee2` (feat)

## Files Created/Modified
- `internal/events/types.go` - EventType constants and SessionEvent struct with JSON tags
- `internal/events/bus.go` - In-process pub/sub bus with non-blocking publish and subscriber management
- `internal/events/analyzer.go` - Polling session analyzer that detects status transitions and publishes events
- `internal/handler/events.go` - WebSocket handler for /sessions/{id}/events endpoint
- `internal/handler/deps.go` - Added EventSubscriber interface
- `cmd/gateway/main.go` - Wired event bus, analyzer, event handler, route, and shutdown lifecycle

## Decisions Made
- Used `List()` instead of `All()` for SessionLister interface — plan specified `All()` but Registry actually exposes `List()`
- Event bus channel capacity 64 (lighter than PTY's 256) — events are smaller and less frequent than raw PTY frames
- Analyzer does not emit events on first discovery of a session — only on actual status transitions
- Shutdown order: analyzer.Stop() → eventBus.Close() → PTY streamers → HTTP server

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] SessionLister interface method name mismatch**
- **Found during:** Task 1 (analyzer.go)
- **Issue:** Plan specified `All() []*session.Session` but Registry only has `List() []*Session`
- **Fix:** Used `List()` in the SessionLister interface to match actual Registry method
- **Files modified:** internal/events/analyzer.go
- **Verification:** `go build ./...` passes
- **Committed in:** 7e67a15 (Task 1 commit)

---

**Total deviations:** 1 auto-fixed (1 bug)
**Impact on plan:** Minor naming correction. No scope creep.

## Issues Encountered
None

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- Event bus and analyzer operational, ready for Plan 02 (FCM push notifications)
- EventSubscriber interface available for additional handler integrations
- Analyzer's StatusDetectorFunc pattern allows future enhancement of detection logic

## Self-Check: PASSED

All 6 key files verified on disk. Both task commits (7e67a15, c7f5ee2) found in git log.

---
*Phase: 04-events-notifications*
*Completed: 2026-02-24*
