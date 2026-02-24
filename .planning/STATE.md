# Project State: ocgw

**Last updated:** 2026-02-24
**Session:** Completed quick/1-PLAN.md (ocgwctl CLI client — Tailscale peer discovery, session mgmt, terminal attach)

---

## Project Reference

**Core Value:** Anyone or anything authorized can start, watch, and control an opencode session from anywhere — and sessions keep running whether or not a client is connected.

**Stack:** Go 1.26 daemon — chi, coder/websocket, creack/pty, golang-jwt/jwt v5, firebase-admin-go v4; Flutter mobile client with xterm.dart + FCM.

**Architecture:** Single binary daemon. Shared tmux socket at `/run/tmux-shared/opencode.sock` (group: ocgateway, mode: 2770). Two principals: human JWT + openclaw service token. WebSocket dual-channel protocol (binary PTY frames + text JSON events). Event Analyzer → FCM for push notifications.

---

## Current Position

**Phase:** 4 — Events & Notifications
**Plan:** 3 of 3 complete (04-01, 04-02, 04-03 done)
**Status:** Milestone complete

```
Progress: [ Phase 1 ][ Phase 2 ][ Phase 3 ][ Phase 4 ][ Phase 5 ][ Phase 6 ]
           ██████████  ██████████  ██████████  ██████████  ░░░░░░░░░  ░░░░░░░░░
```

---

## Phase Summary

| Phase | Goal | Status |
|-------|------|--------|
| 1. Foundation | tmux socket validated, daemon skeleton, auth middleware | **Complete** (2026-02-24) |
| 2. Session REST API | Full session lifecycle CRUD with persistence + tests | **Complete** (2026-02-24) |
| 3. PTY Streaming | Binary WebSocket PTY stream, input, resize | **Complete** (2026-02-24) |
| 4. Events & Notifications | Structured events, FCM push, openclaw API access | **Complete** (2026-02-24) |
| 5. Flutter Mobile Client | Session list, terminal view, notifications, reconnect, multi-session | Not started |
| 6. Integration & Hardening | Race-clean, zombie-free, permission-verified, Tailscale-isolated | Not started |

---

## Performance Metrics

| Metric | Value |
|--------|-------|
| Requirements total | 22 |
| Requirements complete | 17 (AUTH-01, AUTH-02, AUTH-03, INFR-01, INFR-02, INFR-03, SESS-01, SESS-02, SESS-03, SESS-04, SESS-05, TERM-01, TERM-02, TERM-03, EVNT-01, EVNT-02, EVNT-03) |
| Phases complete | 4 / 6 |
| Plans complete | 3 / 3 (Phase 1), 5 / 5 (Phase 2), 3 / 3 (Phase 3), 3 / 3 (Phase 4) |
| Phase 01-03 duration | 15 min (2 tasks, 5 files) |
| Phase 01-02 duration | 4 min (2 tasks, 5 files) |
| Phase 01-foundation P01 | 35min | 2 tasks | 1 files |
| Phase 02-01 duration | 2 min (2 tasks, 6 files) |
| Phase 02-02 duration | 10 min (2 tasks, 2 files) |
| Phase 02-03 duration | 2 min (3 tasks, 3 files) |
| Phase 02-04 duration | 2 min (2 tasks, 4 files) |
| Phase 02-05 duration | 3 min (2 tasks, 4 files) |
| Phase 03-01 duration | 2 min (2 tasks, 3 files) |
| Phase 03-02 duration | 2 min (2 tasks, 3 files) |
| Phase 03-03 duration | 5 min (2 tasks, 4 files) |
| Phase 04-01 duration | 2 min (2 tasks, 6 files) |
| Phase 04-02 duration | 3 min (2 tasks, 7 files) |
| Phase 04-03 duration | 5 min (2 tasks, 6 files) |
| Quick-1 duration | 3 min (2 tasks, 6 files) |

## Accumulated Context

### Key Decisions

| Decision | Rationale | Outcome |
|----------|-----------|---------|
| Shared tmux socket via `/run/tmux-shared/opencode.sock` | Avoids cross-user PTY permission hell; group `ocgateway` owns the socket directory | **Validated** — openclaw (uid=947) confirmed working |
| tmux -S (not -L) for socket path | -L creates UID-scoped /tmp/tmux-<UID>/ dirs (mode 0700) blocking cross-user access | Implemented |
| chmod 660 must run after tmux server start | tmux 3.6a resets socket to 0600 on every server start; socket-mode config option does not exist | Implemented — Phase 2 gateway must re-chmod on startup |
| Go for gateway, single binary | Single binary, PTY libraries mature (creack/pty v1.1.24), great HTTP/WebSocket | Selected |
| Hybrid output: binary PTY frames + text JSON events on one WebSocket | Raw for interactive terminal rendering; structured for status/notifications; single connection | Selected |
| Two-principal auth only (human JWT + openclaw service token) | No user management complexity justified in v1 | Selected |
| Tailscale for remote access, bind to Tailscale interface only | Offloads network security; no TLS cert management | Selected |
| `coder/websocket` over `gorilla/websocket` | Explicit concurrent write safety; modern API | Selected |
| Direct `/dev/pts/N` PTY reading (not pipe-pane/capture-pane) | capture-pane mangles ANSI sequences; pipe-pane is not a live stream | Selected (pending tmux version validation) |
| `Principal{Kind, Permissions}` type in auth middleware from day 1 | Retrofitting permission scoping is a known pitfall; must be designed first | Selected |
| OpenclawPermissions excludes PermSendInput | openclaw cannot send keystrokes to sessions — deliberate security boundary | Implemented |
| RequireAuth checks static token before JWT; parser created once in closure | Performance optimization for openclaw hot path; avoids per-request parser construction | Implemented |
| Go 1.25.5 minimum (tailscale@v1.94.2 constraint) | tailscale.com@v1.94.2 requires go >= 1.25.5; chi's 1.22 minimum was not the binding constraint | Implemented |
| local.Client{}.Status(ctx) for Tailscale IP discovery | Zero-value Client is valid; no additional setup required per pkg.go.dev docs | Implemented |
| Centralized Executor.run() for all tmux commands | Prevents forgetting -S socketPath; enforces exec.CommandContext for timeout | Implemented |
| needsInputPatterns as extensible string slice | Patterns can be refined in Phase 4 with structured event parsing | Implemented |
| Atomic AddIfUnderLimit in Registry | Write lock held across count check + insertion prevents concurrent create race | Implemented |
| Rediscovered sessions lose display name | Name = ID on restart; metadata is lost — acceptable for v1 | Implemented |
| writeJSON/writeError shared helpers | Consistent JSON error format `{"error": "message"}` across all endpoints | Implemented |
| Probe endpoints preserved | Useful for testing and Phase 6 integration validation | Implemented |
| Stdlib testing only (no testify) | testify not in go.mod, unnecessary for straightforward assertions | Implemented |
| tmux integration tests skip gracefully | exec.LookPath check before tmux-dependent tests; pure logic tests always run | Implemented |
| Consumer-side interfaces for handler testability | TmuxOperator and StatusDetector defined in handler package (Go idiom: define where consumed) | Implemented |
| StatusDetector as function type | Single-method abstractions are idiomatic as func types in Go; closure-based DI in main.go | Implemented |
| Non-blocking fan-out with closeSlow | Buffered channels + select/default prevents slow subscriber from blocking PTY reader (Pitfall 2) | Implemented |
| 256-slot subscriber channel buffer | 256 × ~4KB = ~1MB max buffered per client; balances eviction frequency vs memory usage | Implemented |
| PTYSubscription interface in handler pkg | Abstracts pty.Subscriber creation so handler never imports pty package directly | Implemented |
| PermAttachSession for WS upgrade, PermSendInput for input only | Both human and openclaw can connect; only human can send keystrokes | Implemented |
| context.Background() after WebSocket Accept | r.Context() is tied to HTTP request lifecycle; WebSocket outlives it (Pitfall 4) | Implemented |
| Thread-safe mock types for WebSocket tests | Handler runs in httptest server goroutine; test goroutine reads mock state → mutex required | Implemented |
| Pipe-based PTY simulation via /proc/self/fd | os.Pipe gives anonymous fd; /proc/self/fd/<N> provides named path for Start() | Implemented |
| SessionLister uses List() not All() | Registry exposes List(); plan said All() which doesn't exist | Implemented |
| Event bus channel capacity 64 | Events smaller/less frequent than PTY frames; 64 sufficient vs PTY's 256 | Implemented |
| Analyzer skips first-seen sessions | No event on initial discovery, only on actual status transitions | Implemented |
| No-op Notifier when FCMCredentialFile empty | Gateway runs without Firebase credentials for development | Implemented |
| HasConnectedClients via PTY SubscriberCount | If PTY streamer has subscribers, WS client is watching — skip FCM | Implemented |
| FCM fire-and-forget sends | Errors logged, never propagated to event pipeline per PITFALLS.md | Implemented |
| PermCreateSession guards /device-tokens | Any session-creating principal can register for push notifications | Implemented |
| Pre-subscribe to bus before analyzer transitions | Avoids test timing race between event publish and subscriber registration | Implemented |
| Test isUnregistered via string-matching only | No Firebase credentials needed for FCM error classification tests | Implemented |
| INFR-02 verified via dedicated test cases | openclaw access tested for all endpoint types: REST, WS stream, WS events, input rejection | Validated |
| Manual os.Args parsing for ocgwctl CLI | Only 5 subcommands; no external CLI framework needed | Implemented |
| golang.org/x/term for raw terminal in ocgwctl | POSIX-only acceptable for this project; enables raw mode + SIGWINCH | Implemented |
| context.Background() for WS Dial in ocgwctl | Signal context cancels too early; WS connection must outlive signal handling | Implemented |

### Critical Prerequisites (Phase 1)

- ~~**openclaw container UID unknown**~~ — **Resolved**: uid=947(openclaw), gid=947(openclaw), member of ocgateway(1002)
- ~~**Target Linux distro + tmux version**~~ — **Resolved**: tmux 3.6a, /run is tmpfs (systemd standard); `#{pane_tty}` query supported
- **Flutter target platforms (iOS vs Android)** — APNs entitlements (iOS) vs notification channels (Android) affect Phase 5 FCM implementation

### Pitfalls to Watch

1. ~~**tmux socket directory permissions**~~ — **Validated** (01-01) and **Implemented** (02-02). Gateway startup calls `EnsureSocketPermissions()` (chmod 660) before serving
2. **WebSocket concurrent write panics** — Single writer goroutine per connection from day 1; never retrofit
3. **PTY window size** — Must send on connect AND on resize; `stty size` inside pane must match Flutter viewport
4. **FCM token expiry** — Flutter must push token on refresh; gateway must delete `UNREGISTERED` tokens on FCM error
5. **Zombie child processes** — Every `exec.Command().Start()` needs `cmd.Wait()` in a goroutine; test with 100 cycles

### Todos

- [x] Resolve openclaw container UID — uid=947(openclaw), ocgateway(1002)
- [x] Confirm target Linux distribution and tmux version — tmux 3.6a, /run tmpfs
- [ ] Determine Flutter target platforms (iOS, Android, or both) before Phase 5 planning

### Blockers

*(none)*

---

## Session Continuity

### How to Resume

1. Read this STATE.md for current position
2. Read ROADMAP.md for phase structure and success criteria
3. Phase 4 complete — run `/gsd-plan-phase 5` to plan Flutter Mobile Client

### Files to Know

| File | Purpose |
|------|---------|
| `.planning/PROJECT.md` | Core value, constraints, key decisions |
| `.planning/REQUIREMENTS.md` | All requirements with phase traceability |
| `.planning/ROADMAP.md` | Phase structure, success criteria, progress |
| `.planning/STATE.md` | This file — current position and context |
| `.planning/research/SUMMARY.md` | Architecture decisions, stack versions, pitfalls |
| `.planning/research/PITFALLS.md` | Detailed pitfall catalog with validation tests |
| `.planning/research/ARCHITECTURE.md` | Component diagram, data flow, package structure |

---

*State initialized: 2026-02-23*
