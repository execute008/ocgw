# Project Research Summary

**Project:** ocgw
**Domain:** Go daemon — tmux session gateway with PTY streaming, WebSocket API, FCM push notifications, cross-user shared tmux
**Researched:** 2026-02-23
**Confidence:** HIGH

---

## Executive Summary

The ocgw is a Go daemon that bridges two principals (a human Flutter mobile client and an AI agent service called openclaw) to persistent tmux sessions running opencode. The project sits at the intersection of three well-understood domains — terminal-over-network (GoTTY/ttyd pattern), mobile push notifications (FCM), and cross-process Unix IPC (PTY + shared sockets) — none of which are individually novel, but their combination is unique and requires careful attention to several hard interaction points. The recommended architecture is a single Go binary using chi for routing, coder/websocket for WebSocket connections, creack/pty for PTY access, golang-jwt/jwt v5 for auth, and firebase-admin-go for FCM — all verified against current releases as of Feb 2026.

The key architectural insight is that openclaw must never access tmux directly. All cross-user access flows through the gateway REST API, which is the sole tmux client. This is enforced via a group-owned Unix socket at `/run/tmux-shared/opencode.sock` that allows exe008 (gateway user) and the openclaw container user to share a single tmux server namespace without privilege escalation. This single socket design is the architectural moat that makes the whole system work — and it must be validated on the actual target system before building anything else.

The primary risks are: (1) Linux socket directory permissions silently blocking cross-user access — test with `tmux -S <socket> ls` from the openclaw user identity before any gateway code is written; (2) WebSocket concurrent write panics when PTY stream and structured events share a connection — must be designed with a channel-based single-writer goroutine from day one, not retrofitted; (3) FCM token lifecycle management — stale tokens cause silent notification failures and must be handled from the first FCM implementation. All other risks are well-understood and have clear mitigations documented in PITFALLS.md.

---

## Key Findings

### Recommended Stack

The stack is all-Go, heavily stdlib-leaning, with five external dependencies for the non-trivial problems. Go 1.26 is the current runtime (released 2026-02-10); minimum usable version is Go 1.22 due to chi v5.2.5 constraints. The gateway is a single binary deployed as a systemd unit running as `exe008`. No database, no TLS cert management (Tailscale handles network security), no framework — just net/http + chi middleware on top.

**Core technologies:**
- **Go 1.26** — runtime; single binary, first-class goroutines/PTY/process support
- **`go-chi/chi` v5.2.5** — HTTP router + middleware; stdlib-compatible, zero external deps beyond stdlib
- **`coder/websocket` v1.8.14** — WebSocket server; modern fork of nhooyr/websocket, context-aware, zero-alloc; preferred over gorilla/websocket (no concurrent write support) for new code
- **`creack/pty` v1.1.24** — PTY creation and streaming; the definitive Go PTY library (25k dependent projects)
- **`golang-jwt/jwt` v5.3.1** — JWT token auth; community standard (8.9k stars, 72k dependents)
- **`firebase/firebase-admin-go` v4.19.0** — FCM push via official Firebase SDK; only path to FCM v1 API
- **`os/exec` + tmux subprocess** — tmux control; no Go tmux library exists; shell-out is the ecosystem standard

**Critical version note:** `creack/pty` v2 tag appears on pkg.go.dev but is NOT released — use v1.1.24. FCM legacy HTTP API (key-based) is deprecated; use firebase-admin-go v4 with OAuth2 service account.

### Expected Features

The product must ship ten features in v1 to be usable; nothing is optional. The killer differentiator is FCM push notifications — no comparable open-source terminal gateway does push to mobile. The two-principal permission model and cross-user tmux socket are the architectural moats.

**Must have (table stakes):**
- **Auth: bearer token (two principals)** — without auth the API is not safely exposable on Tailscale
- **Session lifecycle API (create, list, attach, stop)** — core CRUD; useless without this
- **Raw PTY WebSocket stream** — interactive terminal is the whole point
- **Terminal resize (SIGWINCH propagation)** — broken output without it; treat as part of the PTY protocol, not polish
- **Session persistence via tmux** — sessions survive client disconnect; tmux's core value prop
- **Structured session events** — needed for notifications; emit `needs_input` / `completed` / `exited`
- **FCM push notifications** — the killer feature; why you want a mobile app vs SSH
- **Flutter terminal view (xterm.dart)** — only viable Flutter terminal renderer; no alternative
- **Flutter session list + start/stop controls** — minimum UI for session management
- **Shared tmux socket (group permissions)** — required for openclaw cross-user access

**Should have (competitive — v1.x):**
- Scrollback buffer on reconnect — users lose context after disconnect; trigger: validated user feedback
- Capture-pane REST endpoint — review what happened while away
- Permission scoping enforcement — openclaw service token rejected on human-only (send-keys) endpoints

**Defer (v2+):**
- Multiple simultaneous sessions in Flutter — mobile UX complexity not validated yet
- Session templates / startup scripts — no validated need
- Web UI / browser terminal — explicitly out of scope per PROJECT.md
- Session recording / asciinema replay — storage and playback complexity not worth v1 investment

### Architecture Approach

The gateway is a layered Go daemon with nine internal packages in a strict dependency order: `config` → `auth` → `session/tmux` → `pty` → `events` → `notify` → `ws` → `api` → `cmd/gateway`. This ordering enables incremental build-and-test: the first three layers require no network or PTY, the middle layers require only a running tmux server, and the outer layers require external services (FCM, WebSocket client) which should be mocked in unit tests.

The central data flow is: tmux pane output → PTY reader goroutine → fan-out broadcaster → (1) WebSocket Hub per-session subscriber set → Flutter/openclaw clients as binary WebSocket frames, and (2) Event Analyzer goroutine → structured JSON events → WebSocket text frames + FCM push notifications. Client input flows back: Flutter sends keystrokes as JSON `{"type":"input","data":"..."}` → WebSocket Hub → `tmux send-keys`. This dual-channel design (binary PTY + text events on a single WebSocket connection) eliminates the need for two connections per session.

**Major components:**
1. **HTTP Server + Auth Middleware** — chi router listening on Tailscale interface; JWT/static token validation; attaches `Principal{Kind, Permissions}` to request context
2. **Session Manager** — in-memory `sync.RWMutex`-guarded map; executes all tmux subcommands via `os/exec -S <socket>`; owns session lifecycle with `context.Context` cancellation
3. **PTY Reader / FanOut Broadcaster** — goroutine per session reading `/dev/pts/N` directly (preferred over pipe-pane); non-blocking channel-based fan-out to N subscribers; slow clients are dropped
4. **Event Bus + Analyzer** — pattern-matching on raw PTY bytes to emit structured events; in-process buffered channels; decoupled from streaming layer
5. **WebSocket Hub** — per-session subscriber registry; single writer goroutine per connection draining a `chan WebSocketMessage`; handles binary PTY + text JSON on same connection
6. **Notification Service** — FCM wrapper (appleboy/go-fcm); fire-and-forget with error logging; skips FCM if that session already has a connected WebSocket client
7. **State Store** — in-memory session registry (ID, status, FCM tokens, subscriptions); `sync.RWMutex`-guarded; no DB in v1

### Critical Pitfalls

1. **tmux socket directory permissions block cross-user access silently** — Use `tmux -S /run/tmux-shared/opencode.sock` (full path with `-S` flag, not `-L`); create the directory with group `ocgateway`, mode `2770`; verify with `tmux -S <socket> ls` from the openclaw container user identity *before writing any gateway code*. This is the #1 project risk.

2. **WebSocket concurrent write panics in production** — The gorilla/websocket (and coder/websocket) docs explicitly forbid concurrent writes. The PTY reader goroutine + event delivery goroutine will both try to write the same connection. Use a single dedicated writer goroutine per connection draining a `chan WebSocketMessage` — design this from the first line of WebSocket code, never retrofit.

3. **PTY window size never set → TUI apps render garbage** — Clients must send initial terminal dimensions on connect and on resize events. Gateway calls `tmux resize-window -t <id> -x <cols> -y <rows>` on receipt. Treat as a protocol requirement, not an enhancement. `stty size` inside the pane must match the Flutter viewport.

4. **FCM token expiry causes silent notification failures** — Tokens expire on app reinstall or FCM rotation. Flutter must implement `FirebaseMessaging.onTokenRefresh` to push new tokens to the gateway. Gateway must parse FCM `UNREGISTERED`/`NOT_FOUND` responses and delete stale tokens. Test by reinstalling the Flutter app.

5. **Zombie child processes accumulate → fork failures** — Every `exec.Command(...).Start()` requires a `cmd.Wait()` call in a goroutine, regardless of whether the exit code is needed. Implement a process registry. Validate with 100 session create/destroy cycles checking `ps aux | grep defunct`.

6. **Hardcoding `isAuthenticated` bool instead of `Principal` type** — Once handlers are written with a boolean auth check, scoping openclaw to read-only is a painful retrofit. The `Principal{Kind, Permissions}` type must be in the auth middleware from day one.

7. **`pipe-pane` / `capture-pane` for interactive streaming** — `capture-pane` is a screen snapshot, not a stream; it mangles ANSI sequences. Use direct `/dev/pts/N` reading (query `#{pane_tty}` via `tmux display -p`) for the PTY stream. Use `tmux send-keys` for writing. This is an architecture decision that cannot be easily changed after the WebSocket layer is built.

---

## Implications for Roadmap

Based on the dependency graph in ARCHITECTURE.md and the phase warnings in PITFALLS.md, the build order is clear: infrastructure validation before any network code, auth before any API handler, session + PTY before WebSocket, events before FCM, then Flutter integration.

### Phase 1: Foundation — tmux Infrastructure + Daemon Skeleton

**Rationale:** Three critical pitfalls (tmux socket cross-user access, zombie processes, Tailscale interface binding) must be solved and *validated* before any gateway logic is written. If the shared socket doesn't work from the openclaw user, the entire project premise fails. Build and test the plumbing first.
**Delivers:** Running Go daemon skeleton; shared tmux socket validated from both user identities; `tmux new/ls/kill-session` wrappers working; process reaping in place; gateway binds only to Tailscale interface; session state machine defined with explicit TTL/cleanup policy.
**Addresses:** Session lifecycle, session persistence, shared tmux socket, Tailscale binding
**Avoids:** Pitfalls 1 (socket permissions), 5 (zombie processes), 9 (session accumulation), 10 (interface binding)

### Phase 2: Auth + Session REST API

**Rationale:** Auth is required by every other component. The `Principal` type must be designed before any handler is written (Pitfall 7). Session CRUD over REST is the foundation for all WebSocket and FCM work.
**Delivers:** JWT validation middleware with `Principal{Kind: Human|Openclaw, Permissions}` type attached to context; two token classes enforced at handler level; `POST /sessions`, `GET /sessions`, `GET /sessions/{id}`, `DELETE /sessions/{id}` endpoints; FCM token registration endpoint.
**Uses:** `golang-jwt/jwt` v5.3.1, `go-chi/chi` v5.2.5
**Avoids:** Pitfall 7 (auth scoping), security mistakes (token expiry validation, session name injection)

### Phase 3: PTY Streaming + WebSocket

**Rationale:** The PTY reader, fan-out broadcaster, and WebSocket hub are the core of the product. Concurrent write safety (Pitfall 2), window resize (Pitfall 3), streaming mechanism choice (Pitfall 4), and UTF-8 frame handling (Pitfall 8) must all be addressed here.
**Delivers:** PTY reader goroutine reading `/dev/pts/N` directly; non-blocking fan-out broadcaster with slow-client drop; WebSocket Hub with single-writer-goroutine-per-connection pattern; dual-channel protocol (binary PTY + text JSON); resize message handling; client input → `tmux send-keys` path.
**Uses:** `coder/websocket` v1.8.14, `creack/pty` v1.1.24, `os/exec` (tmux send-keys, resize-window)
**Implements:** PTY Reader/Broadcaster, WebSocket Hub components
**Avoids:** Pitfalls 2 (concurrent write), 3 (window resize), 4 (streaming mechanism), 8 (UTF-8 frames)

### Phase 4: Structured Events + FCM Push

**Rationale:** Events depend on the PTY fan-out (Phase 3 output). FCM depends on events. This phase adds the "killer feature" layer on top of working PTY streaming.
**Delivers:** Event Analyzer with configurable pattern matching (`needs_input`, `completed`, `exited`, `error_detected`); in-process Event Bus (buffered channels); FCM integration via firebase-admin-go with token refresh handling and `UNREGISTERED` error handling; FCM skip logic when session has connected WebSocket client.
**Uses:** `firebase/firebase-admin-go` v4.19.0 (or `appleboy/go-fcm` v1.2.7)
**Avoids:** Pitfall 6 (FCM token expiry), performance trap (blocking FCM call in hot path)

### Phase 5: Flutter Mobile Client

**Rationale:** Flutter client can be built in parallel with server phases 3-4 but requires working WebSocket PTY endpoint to validate end-to-end. xterm.dart is the only viable terminal renderer; no alternatives exist.
**Delivers:** Session list screen (REST); session creation UI; xterm.dart terminal view consuming binary WebSocket PTY stream; JSON event handling for session state indicators; resize events sent on viewport change; FCM notification handling (foreground/background/terminated via background isolate); exponential backoff reconnect with state recovery.
**Uses:** `xterm` v4.0.0 (pub.dev), `firebase_messaging` FlutterFire plugin
**Avoids:** UX pitfalls (no reconnect logic, wrong initial size, FCM notification with no context, no idle/active indicator)

### Phase 6: Integration + Hardening

**Rationale:** The "looks done but isn't" checklist from PITFALLS.md requires explicit validation of every cross-cutting concern before shipping.
**Delivers:** End-to-end testing with openclaw container user executing the full checklist; `go test -race` clean with concurrent PTY + event delivery; 100-session zombie test; FCM reinstall test; Tailscale isolation test; session TTL cleanup test; principal scoping 403 test.
**Avoids:** All pitfalls — final validation gate

### Phase Ordering Rationale

- **Foundation before network code** — socket validation (Phase 1) cannot be parallelized with Phase 2+; a failed socket test invalidates the entire project premise
- **Auth before API handlers** — `Principal` type must be in every handler from birth (Pitfall 7 is "never acceptable" per the technical debt table)
- **PTY mechanism decided in Phase 1 design doc** — Pitfall 4 explicitly states this is a Phase 1 architecture decision; the streaming layer (Phase 3) implements the decided mechanism
- **Events before FCM** — Event Bus is the producer; FCM is the consumer; can't build FCM without knowing the event schema
- **Flutter after server PTY is working** — xterm.dart integration validates the full binary WebSocket frame protocol; builds against a real endpoint
- **Hardening as final phase** — the checklist in PITFALLS.md is a go/no-go gate, not ongoing quality work

### Research Flags

**Phases needing deeper research during planning:**

- **Phase 1 (tmux socket cross-user):** Must verify on the actual target Linux system that `/run/tmux-shared/` is on a tmpfs with the right behavior, and that the openclaw container's UID is known. The ARCHITECTURE.md note flags this as MEDIUM confidence for the specific `/run/tmux-shared/` path.
- **Phase 3 (PTY reading mechanism):** ARCHITECTURE.md recommends Option B (direct `/dev/pts/N`) but rates it MEDIUM confidence. Verify tmux version on target system supports `#{pane_tty}` query. If tmux version is < 3.x, may need to fall back to `pipe-pane`.
- **Phase 5 (Flutter FCM background isolate):** FCM handling for all three app states (foreground/background/terminated) in Flutter requires a background isolate. This pattern is well-documented in FlutterFire docs but has platform-specific nuances (iOS APNs entitlements, Android notification channels) that may need targeted research during planning.

**Phases with standard patterns (skip research-phase):**

- **Phase 2 (Auth):** golang-jwt/jwt v5 is well-documented; chi middleware composition is standard. JWT validation with two token types is a textbook pattern.
- **Phase 4 (FCM integration):** firebase-admin-go v4 SDK has clear messaging API. The only non-standard concern (token refresh handling) is explicitly documented in Firebase docs.
- **Phase 6 (Integration testing):** Standard Go testing patterns; the checklist is clearly defined in PITFALLS.md.

---

## Confidence Assessment

| Area | Confidence | Notes |
|------|------------|-------|
| Stack | HIGH | All library versions verified against official GitHub releases and pkg.go.dev as of 2026-02-23. Go 1.26 confirmed released 2026-02-10. One caveat: firebase-admin-go v4 officially tests against Go 1.23/1.24; 1.26 untested but Go maintains backward compat. |
| Features | HIGH (core) / MEDIUM (mobile patterns) | Terminal gateway features are cross-validated against GoTTY, ttyd, tmate, iTerm2 control mode. Mobile-specific FCM+Flutter interaction patterns are MEDIUM confidence pending Flutter target platform validation (iOS vs Android specifics). |
| Architecture | HIGH (patterns) / MEDIUM (socket specifics) | Fan-out, context-scoped goroutines, dual-channel WebSocket, two-principal auth are all well-proven Go patterns. The specific `/run/tmux-shared/` socket path and directory permissions are MEDIUM confidence — must be validated on the target Linux system. |
| Pitfalls | HIGH | All 10 pitfalls are sourced from official documentation (tmux man page, gorilla/websocket pkg.go.dev, FCM docs, creack/pty repo). The "looks done but isn't" checklist maps each pitfall to a concrete validation test. |

**Overall confidence: HIGH**

### Gaps to Address

- **openclaw container UID:** Not known at research time. The shared group setup (`usermod -aG ocgateway <openclaw-uid>`) requires knowing the container user's UID/username. Resolve before Phase 1 implementation.
- **Target Linux distribution and tmux version:** `/run/tmux-shared/` assumes `/run` is a tmpfs (standard on systemd-based distros). Confirm. Also confirm tmux version ≥ 3.2 if `server-access` command is used as a supplement to socket permissions.
- **Flutter target platforms:** Research flagged iOS APNs entitlements and Android notification channel configuration as platform-specific gaps for Phase 5 FCM integration.
- **opencode session detection heuristics:** The Event Analyzer's pattern matching for `needs_input` / `completed` states requires knowing opencode's actual output patterns. This cannot be researched generically — requires running opencode and observing its PTY output. Defer to Phase 4 implementation with a configurable regex approach.

---

## Sources

### Primary (HIGH confidence)
- `coder/websocket` v1.8.14 — https://github.com/coder/websocket — WebSocket server, concurrency model
- `creack/pty` v1.1.24 — https://pkg.go.dev/github.com/creack/pty — PTY API, Setsize, pane_tty
- `golang-jwt/jwt` v5.3.1 — https://github.com/golang-jwt/jwt/releases/tag/v5.3.1 — JWT validation
- `firebase/firebase-admin-go` v4.19.0 — https://github.com/firebase/firebase-admin-go/releases/tag/v4.19.0 — FCM messaging
- `go-chi/chi` v5.2.5 — https://github.com/go-chi/chi/releases/tag/v5.2.5 — HTTP routing
- Go 1.26 release — https://go.dev/doc/devel/release — runtime version
- tmux(1) man page — https://man7.org/linux/man-pages/man1/tmux.1.html — `-S` flag, pipe-pane, server-access
- unix(7) man page — https://man7.org/linux/man-pages/man7/unix.7.html — socket directory permissions
- gorilla/websocket pkg.go.dev — https://pkg.go.dev/github.com/gorilla/websocket — concurrency model (concurrent write prohibition)
- xterm (pub.dev) v4.0.0 — https://pub.dev/packages/xterm — Flutter terminal renderer, write(bytes) API
- Firebase FCM docs — https://firebase.google.com/docs/cloud-messaging/auth-server — HTTP v1 API, OAuth2, legacy deprecation

### Secondary (MEDIUM confidence)
- `appleboy/go-fcm` v1.2.7 — https://github.com/appleboy/go-fcm — alternative FCM wrapper, token error handling patterns
- GoTTY (github.com/yudai/gotty) — terminal-over-WebSocket architecture reference
- ttyd (github.com/tsl0922/ttyd) — feature comparison reference
- tmate (github.com/tmate-io/tmate) — session sharing architecture reference
- gorush (github.com/appleboy/gorush) — FCM Go integration patterns reference

### Tertiary (LOW confidence — needs validation)
- opencode output patterns for `needs_input`/`completed` heuristics — requires empirical observation of running opencode sessions
- iOS APNs entitlement requirements for FCM in background — Apple developer docs, not yet verified against target deployment

---

*Research completed: 2026-02-23*
*Ready for roadmap: yes*
