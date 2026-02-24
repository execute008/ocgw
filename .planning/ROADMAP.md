# Roadmap: ocgw

**Created:** 2026-02-23
**Depth:** Standard
**Coverage:** 22/22 v1 requirements mapped ✓

---

## Phases

- [ ] **Phase 1: Foundation** — Shared tmux socket validated, daemon skeleton running, Tailscale binding, auth middleware with Principal type
- [ ] **Phase 2: Session REST API** — Full session lifecycle over REST (create, list, get, stop) with auth enforcement
- [x] **Phase 3: PTY Streaming** — Raw PTY output over WebSocket, keystroke input, terminal resize propagation
- [x] **Phase 4: Events & Notifications** — Structured JSON events, FCM push to Flutter, openclaw API access (completed 2026-02-24)
- [ ] **Phase 5: Flutter Mobile Client** — Session list, interactive terminal, FCM notifications, reconnect, multi-session view
- [ ] **Phase 6: Integration & Hardening** — End-to-end validation, race detection, zombie test, permission scoping, go/no-go gate

---

## Progress

| Phase | Plans Complete | Status | Completed |
|-------|----------------|--------|-----------|
| 1. Foundation | 3/3 | **Complete** | 2026-02-24 |
| 2. Session REST API | 5/5 | **Complete** | 2026-02-24 |
| 3. PTY Streaming | 3/3 | **Complete** | 2026-02-24 |
| 4. Events & Notifications | 0/3 | Complete    | 2026-02-24 |
| 5. Flutter Mobile Client | 0/? | Not started | - |
| 6. Integration & Hardening | 0/? | Not started | - |

---

## Phase Details

### Phase 1: Foundation
**Goal**: The daemon skeleton runs, binds only to the Tailscale interface, connects to a shared tmux socket accessible by both user identities, and enforces two-principal auth on every request — before any business logic is written.
**Depends on**: Nothing (first phase)
**Requirements**: INFR-01, INFR-03, AUTH-01, AUTH-02, AUTH-03
**Success Criteria** (what must be TRUE when this phase completes):
  1. Running `tmux -S /run/tmux-shared/opencode.sock ls` from the openclaw container user identity returns a valid response (not a permission error)
  2. The gateway binary starts, binds exclusively to the Tailscale interface, and returns HTTP 200 on a `/healthz` endpoint
  3. A request with a valid human JWT token is accepted; a request with a valid openclaw service token is accepted; a request with no token returns HTTP 401
  4. A request using an openclaw token to a human-only endpoint returns HTTP 403
  5. Daemon startup config (token values, socket path, interface) is loaded from a static config file with no hardcoded values
**Plans**: 3 plans

Plans:
- [ ] 01-01-PLAN.md — Shared tmux socket setup and cross-user validation (INFR-01)
- [ ] 01-02-PLAN.md — Daemon skeleton: Go module, config, Tailscale binding, /healthz (INFR-03, AUTH-03)
- [ ] 01-03-PLAN.md — Auth middleware: Principal type, JWT validation, RequirePermission guard (AUTH-01, AUTH-02)

### Phase 2: Session REST API
**Goal**: Clients can create, list, inspect, and stop opencode sessions via a REST API, with sessions persisting in tmux when no client is connected.
**Depends on**: Phase 1
**Requirements**: SESS-01, SESS-02, SESS-03 (attach endpoint), SESS-04, SESS-05
**Success Criteria** (what must be TRUE when this phase completes):
  1. `POST /sessions` creates a new named tmux session running opencode in the specified working directory; the session ID is returned
  2. `GET /sessions` returns all sessions with accurate status (running / idle / needs_input / exited)
  3. `DELETE /sessions/{id}` kills the session and it no longer appears as running
  4. After a client disconnects from a session with persistence enabled, the tmux session continues running (verifiable via `tmux ls`)
  5. Child processes are fully reaped after session stop — no zombie processes accumulate across 10 create/destroy cycles
**Plans**: 5 plans

Plans:
- [ ] 02-01-PLAN.md — Session domain package: types, registry, tmux executor, status detection (SESS-01, SESS-02, SESS-05)
- [ ] 02-02-PLAN.md — REST handlers + gateway wiring: Create/List/Get/Delete endpoints, startup lifecycle (SESS-01, SESS-02, SESS-03, SESS-04, SESS-05)
- [ ] 02-03-PLAN.md — [gap closure] Session package tests: GenerateID, registry CRUD+concurrency, status detection (SESS-01, SESS-02, SESS-05)
- [ ] 02-04-PLAN.md — [gap closure] Auth + config tests: principals, JWT/token middleware, permission guard, TOML loading (AUTH-01, AUTH-02, AUTH-03, INFR-03)
- [ ] 02-05-PLAN.md — [gap closure] Handler tests: testability interfaces, HTTP handler tests with mocks (SESS-01, SESS-02, SESS-03, SESS-04, SESS-05)

### Phase 3: PTY Streaming
**Goal**: Clients receive live terminal output as binary WebSocket frames and can send keystrokes; terminal window size is kept in sync with the Flutter viewport.
**Depends on**: Phase 2
**Requirements**: TERM-01, TERM-02, TERM-03, SESS-03 (WebSocket attach)
**Success Criteria** (what must be TRUE when this phase completes):
  1. Connecting to `WS /sessions/{id}/stream` delivers live PTY output as binary WebSocket frames; TUI output (colors, cursor movement) renders correctly in a terminal emulator
  2. Sending a JSON `{"type":"input","data":"ls\n"}` frame over WebSocket executes the keystroke in the tmux session
  3. Sending a `{"type":"resize","cols":120,"rows":40}` frame updates the tmux pane dimensions; `stty size` inside the pane reflects the new dimensions
  4. Two concurrent WebSocket clients on the same session both receive the same PTY output without either connection panicking or deadlocking
  5. Disconnecting a slow client drops that client's subscription without affecting other connected clients or crashing the PTY reader goroutine
**Plans**: 3 plans

Plans:
- [x] 03-01-PLAN.md — PTY streamer infrastructure: fan-out subscriber pattern + Executor extensions (TERM-01, TERM-02, TERM-03, SESS-03)
- [x] 03-02-PLAN.md — WebSocket stream handler + gateway route wiring (TERM-01, TERM-02, TERM-03, SESS-03)
- [x] 03-03-PLAN.md — PTY streaming tests: streamer fan-out, WebSocket handler, permission checks (TERM-01, TERM-02, TERM-03, SESS-03)

### Phase 4: Events & Notifications
**Goal**: The gateway emits structured session events over WebSocket, pushes FCM notifications to the Flutter app when attention is needed, and openclaw can use the full REST+WebSocket API from its container context.
**Depends on**: Phase 3
**Requirements**: EVNT-01, EVNT-02, EVNT-03, INFR-02
**Success Criteria** (what must be TRUE when this phase completes):
  1. A session state transition (e.g., opencode prompting for input) causes a `{"event":"session_needs_input","session_id":"..."}` JSON frame to arrive on the event WebSocket within 2 seconds
  2. When no WebSocket client is connected to a session, a `needs_input` or `completed` event triggers an FCM push notification to the registered Flutter device
  3. When a Flutter app reinstalls and sends a new FCM token, the old token is replaced; stale `UNREGISTERED` tokens are deleted on FCM error
  4. openclaw (running as its container user) can call `POST /sessions`, `GET /sessions`, `GET /sessions/{id}`, and `WS /sessions/{id}/stream` — and is rejected on send-input endpoints with HTTP 403
**Plans**: 3 plans

Plans:
- [ ] 04-01-PLAN.md — Event bus, session analyzer, WebSocket event endpoint (EVNT-01)
- [ ] 04-02-PLAN.md — FCM push notifications, token management, config update (EVNT-02, EVNT-03)
- [ ] 04-03-PLAN.md — Tests for events, notifications, and INFR-02 openclaw permission verification (EVNT-01, EVNT-02, EVNT-03, INFR-02)

### Phase 5: Flutter Mobile Client
**Goal**: A Flutter mobile app provides full session lifecycle control with a live interactive terminal, push notifications that deep-link to the relevant session, automatic reconnection, and a multi-session view.
**Depends on**: Phase 3 (PTY stream available), Phase 4 (events + FCM available)
**Requirements**: FLUT-01, FLUT-02, FLUT-03, FLUT-04, FLUT-05
**Success Criteria** (what must be TRUE when this phase completes):
  1. Opening the app shows a session list with real-time status badges that update without manual refresh
  2. Tapping a session opens a full-screen xterm.dart terminal view that renders PTY output and accepts keyboard input end-to-end through to the tmux session
  3. A push notification arrives on the device when a session needs input; tapping the notification opens the app directly to that session's terminal view
  4. After a network interruption (airplane mode on/off), the app automatically reconnects to the active session and resumes output without user action
  5. The app displays two or more sessions simultaneously (tabs or split view) with independent terminal state per session
**Plans**: 5 plans

Plans:
- [ ] 05-01-PLAN.md — Flutter project scaffold: pubspec.yaml, models, auth service, gateway REST client, settings screen (FLUT-01, FLUT-02, FLUT-03, FLUT-04, FLUT-05)
- [ ] 05-02-PLAN.md — Session list: Riverpod AsyncNotifier, event-stream refresh, SessionListScreen, SessionCard (FLUT-01)
- [ ] 05-03-PLAN.md — Interactive terminal: xterm.dart TerminalView, binary PTY decode, WebSocket service, connection banner (FLUT-02)
- [ ] 05-04-PLAN.md — FCM deep-link notifications, exponential backoff reconnect, multi-session tabs, final main.dart wiring (FLUT-03, FLUT-04, FLUT-05)
- [ ] 05-05-PLAN.md — Human verification: end-to-end functional test of all FLUT requirements on device (FLUT-01, FLUT-02, FLUT-03, FLUT-04, FLUT-05)

### Phase 6: Integration & Hardening
**Goal**: Every cross-cutting concern is explicitly validated end-to-end; the system passes a concrete go/no-go checklist before being declared shippable.
**Depends on**: Phase 5
**Requirements**: *(cross-cutting — validates all prior requirements; no new requirements assigned)*
**Success Criteria** (what must be TRUE when this phase completes):
  1. `go test -race ./...` passes clean with concurrent PTY streaming and event delivery under load
  2. 100 session create/destroy cycles produce zero zombie processes (verified via `ps aux | grep defunct`)
  3. openclaw service token is rejected on all human-only endpoints (HTTP 403) across every handler — no missing permission checks
  4. Tailscale interface isolation confirmed: gateway does not respond on the loopback or LAN interface (verified via `curl` from a non-Tailscale address)
  5. FCM notification fires within 5 seconds of session state change when no WebSocket client is connected; notification does not fire when a client is actively connected
**Plans**: TBD

---

## Requirement Coverage

| Requirement | Phase | Status |
|-------------|-------|--------|
| INFR-01 | Phase 1 | Pending |
| INFR-03 | Phase 1 | Pending |
| AUTH-01 | Phase 1 | Pending |
| AUTH-02 | Phase 1 | Pending |
| AUTH-03 | Phase 1 | Pending |
| SESS-01 | Phase 2 | Pending |
| SESS-02 | Phase 2 | Pending |
| SESS-03 | Phase 2 + Phase 3 | Pending |
| SESS-04 | Phase 2 | Pending |
| SESS-05 | Phase 2 | Pending |
| TERM-01 | Phase 3 | Pending |
| TERM-02 | Phase 3 | Pending |
| TERM-03 | Phase 3 | Pending |
| EVNT-01 | Phase 4 | Pending |
| EVNT-02 | Phase 4 | Pending |
| EVNT-03 | Phase 4 | Pending |
| INFR-02 | Phase 4 | Pending |
| FLUT-01 | Phase 5 | Pending |
| FLUT-02 | Phase 5 | Pending |
| FLUT-03 | Phase 5 | Pending |
| FLUT-04 | Phase 5 | Pending |
| FLUT-05 | Phase 5 | Pending |

**Total v1:** 22 requirements
**Mapped:** 22 ✓
**Unmapped:** 0 ✓

> Note: SESS-03 (attach to session) spans Phase 2 (REST attach endpoint) and Phase 3 (WebSocket PTY stream). It is *owned* by Phase 2 (REST) and *completed* by Phase 3 (streaming). Phase 6 has no new requirement assignments — it validates prior phases.

---

*Roadmap created: 2026-02-23*
*Last updated: 2026-02-23 — Phase 1 planned (3 plans)*
