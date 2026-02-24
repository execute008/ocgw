---
phase: 04-events-notifications
plan: 02
subsystem: notifications
tags: [fcm, firebase, push-notifications, device-tokens, fire-and-forget]

# Dependency graph
requires:
  - phase: 04-events-notifications
    provides: "Event bus (events.Bus) with pub/sub, session analyzer for status transitions"
provides:
  - "FCM push notification service with no-op mode and UNREGISTERED token cleanup"
  - "Thread-safe in-memory FCM device token store"
  - "REST endpoint POST /device-tokens for FCM token registration"
  - "Notification dispatcher goroutine that sends FCM only when no WS client connected"
affects: [05-flutter-mobile-client]

# Tech tracking
tech-stack:
  added: [firebase.google.com/go/v4, google.golang.org/api]
  patterns:
    - "No-op notifier pattern: empty credential file disables FCM gracefully"
    - "Fire-and-forget FCM sends: errors logged, never propagated to event pipeline"
    - "UNREGISTERED token auto-cleanup on FCM error response"
    - "HasConnectedClients heuristic: PTY subscriber count > 0 means WS client watching"

key-files:
  created:
    - internal/notify/fcm.go
    - internal/notify/tokens.go
    - internal/handler/tokens.go
  modified:
    - internal/handler/deps.go
    - internal/config/config.go
    - config.toml.example
    - cmd/gateway/main.go

key-decisions:
  - "No-op Notifier when FCMCredentialFile is empty — gateway runs without Firebase for development"
  - "HasConnectedClients uses PTY SubscriberCount as heuristic for WS presence"
  - "FCM sends are fire-and-forget per PITFALLS.md — never block event pipeline on FCM latency"
  - "PermCreateSession guards POST /device-tokens — any session-creating principal can register"

patterns-established:
  - "TokenManager consumer-side interface in handler package for testability"
  - "No-op service pattern: empty config disables external dependency gracefully"

requirements-completed: [EVNT-02, EVNT-03]

# Metrics
duration: 3min
completed: 2026-02-24
---

# Phase 4 Plan 2: FCM Push Notifications Summary

**FCM push notification service with firebase-admin-go v4, device token registration endpoint, no-op development mode, UNREGISTERED token auto-cleanup, and WS-presence-aware notification dispatcher**

## Performance

- **Duration:** 3 min
- **Started:** 2026-02-24T12:52:30Z
- **Completed:** 2026-02-24T12:55:54Z
- **Tasks:** 2
- **Files modified:** 7

## Accomplishments
- FCM notifier wrapping firebase-admin-go v4 with no-op mode for credential-less development
- Thread-safe in-memory token store with SetToken/GetToken/DeleteToken/GetAllTokens
- POST /device-tokens endpoint for FCM device token registration with principal-based ID derivation
- Notification dispatcher goroutine that only sends FCM when no WebSocket client is connected to the session
- UNREGISTERED/NOT_FOUND token auto-cleanup on FCM error response
- Config updated with optional fcm_credential_file field

## Task Commits

Each task was committed atomically:

1. **Task 1: Create FCM notification service, token store, and config update** - `a7dd816` (feat)
2. **Task 2: Create token registration endpoint and wire FCM notification pipeline** - `81f0307` (feat)

## Files Created/Modified
- `internal/notify/fcm.go` - FCM client wrapper with no-op mode and UNREGISTERED error handling
- `internal/notify/tokens.go` - Thread-safe in-memory FCM device token store
- `internal/handler/tokens.go` - POST /device-tokens endpoint for FCM token registration
- `internal/handler/deps.go` - Added TokenManager interface
- `internal/config/config.go` - Added FCMCredentialFile field to Config struct
- `config.toml.example` - Added FCM credential documentation section
- `cmd/gateway/main.go` - Wired token store, notifier, dispatcher goroutine, token route, shutdown ordering

## Decisions Made
- No-op Notifier when FCMCredentialFile is empty — allows gateway to run without Firebase credentials during development
- HasConnectedClients uses PTY SubscriberCount > 0 as heuristic — if someone has a PTY stream open, they're watching the session
- FCM sends are fire-and-forget (errors logged, not returned) per PITFALLS.md to avoid blocking the event pipeline on FCM latency
- PermCreateSession guards POST /device-tokens — any authenticated principal that can create sessions can register for push notifications

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered
None

## User Setup Required

**External services require manual configuration.** See [04-02-USER-SETUP.md](./04-02-USER-SETUP.md) for:
- GOOGLE_APPLICATION_CREDENTIALS environment variable
- Firebase Cloud Messaging API enablement

**Note:** FCM is optional — the gateway runs in no-op mode without credentials, suitable for local development.

## Next Phase Readiness
- FCM push notifications operational (when credentials configured)
- Token registration endpoint ready for Flutter client integration
- Ready for Plan 03 (openclaw API access)

## Self-Check: PASSED

All 7 key files verified on disk. Both task commits (a7dd816, 81f0307) found in git log.

---
*Phase: 04-events-notifications*
*Completed: 2026-02-24*
