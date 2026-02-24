# Requirements: ocgw

**Defined:** 2026-02-23
**Core Value:** Anyone or anything authorized can start, watch, and control an opencode session from anywhere — and sessions keep running whether or not a client is connected.

## v1 Requirements

### Session Lifecycle

- [x] **SESS-01**: User can create a new named opencode session with a specified working directory
- [x] **SESS-02**: User can list all sessions with their current status (running / idle / needs_input / exited)
- [x] **SESS-03**: User can attach to an existing session and receive live PTY output
- [x] **SESS-04**: User can stop (kill) a running session
- [x] **SESS-05**: Sessions continue running in tmux when no client is connected

### Terminal I/O

- [x] **TERM-01**: Client receives raw PTY output as binary WebSocket frames
- [x] **TERM-02**: Client can send keystrokes to a session via WebSocket
- [x] **TERM-03**: Terminal window size (cols×rows) is propagated to tmux pane on connect and on resize

### Events & Push Notifications

- [x] **EVNT-01**: Gateway emits structured JSON events over WebSocket for: session_created, session_needs_input, session_completed, session_exited
- [x] **EVNT-02**: Gateway sends FCM push notification to Flutter app when session transitions to needs_input or completed/exited
- [x] **EVNT-03**: Gateway stores Flutter app FCM device token; handles token refresh and UNREGISTERED errors

### Authentication

- [x] **AUTH-01**: Human user authenticates via JWT bearer token with full access (create, list, attach, stop, send input)
- [x] **AUTH-02**: openclaw authenticates via scoped service token (create, list, attach/read — cannot send keystrokes)
- [x] **AUTH-03**: Tokens are configured in a static config file loaded at daemon startup

### Infrastructure & Cross-User Access

- [x] **INFR-01**: Shared tmux server socket at `/run/tmux-shared/opencode.sock` with group-based permissions allowing both exe008 and openclaw container user access
- [x] **INFR-02**: openclaw can use the gateway REST/WebSocket API from its container user context to create, list, and read session output
- [x] **INFR-03**: Gateway binds to Tailscale network interface only (not 0.0.0.0)

### Flutter Mobile App

- [ ] **FLUT-01**: App displays session list with real-time status for all sessions
- [ ] **FLUT-02**: App provides full interactive terminal view using xterm.dart (input and output)
- [ ] **FLUT-03**: App receives FCM push notifications when a session needs attention; tapping notification opens the relevant session
- [ ] **FLUT-04**: App automatically reconnects to a session after a network interruption
- [ ] **FLUT-05**: App can display multiple sessions simultaneously (tab or split view)

## v2 Requirements

### Enhanced Terminal

- **TERM-v2-01**: Client receives scrollback buffer replay on reconnect (last N bytes buffered per session)
- **TERM-v2-02**: REST endpoint to fetch full session scrollback via `tmux capture-pane`

### Operations

- **OPS-v2-01**: Structured event log persisted to disk (queryable session history)
- **OPS-v2-02**: Session startup templates (preconfigured working directory + opencode args)

## Out of Scope

| Feature | Reason |
|---------|--------|
| Web UI / browser terminal | Flutter app covers all human interaction; splits maintenance |
| Multi-user accounts / user management | Two principals only (human + openclaw); any more is 10x scope |
| Session pause / resume (CRIU) | Sessions persist in tmux or are terminated; no intermediate state needed |
| opencode protocol parsing | Gateway treats opencode as opaque terminal process; tight coupling to version would break on opencode updates |
| File transfer (ZMODEM/trzsz) | Not needed for coding agent supervision; capture-pane covers text output needs |
| Read-only sharing links | Out of scope for 2-principal model |
| Session recording / replay | Structured events + scrollback covers the use case with much lower complexity |

## Traceability

| Requirement | Phase | Status |
|-------------|-------|--------|
| INFR-01 | Phase 1 | Complete |
| INFR-03 | Phase 1 | Complete |
| AUTH-01 | Phase 1 | Complete |
| AUTH-02 | Phase 1 | Complete |
| AUTH-03 | Phase 1 | Complete |
| SESS-01 | Phase 2 | Complete |
| SESS-02 | Phase 2 | Complete |
| SESS-03 | Phase 2 + Phase 3 | Complete |
| SESS-04 | Phase 2 | Complete |
| SESS-05 | Phase 2 | Complete |
| TERM-01 | Phase 3 | Complete |
| TERM-02 | Phase 3 | Complete |
| TERM-03 | Phase 3 | Complete |
| EVNT-01 | Phase 4 | Complete |
| EVNT-02 | Phase 4 | Complete |
| EVNT-03 | Phase 4 | Complete |
| INFR-02 | Phase 4 | Complete |
| FLUT-01 | Phase 5 | Pending |
| FLUT-02 | Phase 5 | Pending |
| FLUT-03 | Phase 5 | Pending |
| FLUT-04 | Phase 5 | Pending |
| FLUT-05 | Phase 5 | Pending |

**Coverage:**
- v1 requirements: 22 total
- Mapped to phases: 22
- Unmapped: 0 ✓

> Note: SESS-03 (attach to session) spans Phase 2 (REST attach endpoint) and Phase 3 (WebSocket PTY stream). Phase 6 is a hardening phase that validates all prior requirements — no new requirements are assigned to it.

---
*Requirements defined: 2026-02-23*
*Last updated: 2026-02-23 after roadmap creation — traceability updated, coverage corrected to 22 requirements*
