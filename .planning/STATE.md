# Project State: ocgw

**Last updated:** 2026-02-24
**Session:** Completed 01-02-PLAN.md (daemon skeleton)

---

## Project Reference

**Core Value:** Anyone or anything authorized can start, watch, and control an opencode session from anywhere — and sessions keep running whether or not a client is connected.

**Stack:** Go 1.26 daemon — chi, coder/websocket, creack/pty, golang-jwt/jwt v5, firebase-admin-go v4; Flutter mobile client with xterm.dart + FCM.

**Architecture:** Single binary daemon. Shared tmux socket at `/run/tmux-shared/opencode.sock` (group: ocgateway, mode: 2770). Two principals: human JWT + openclaw service token. WebSocket dual-channel protocol (binary PTY frames + text JSON events). Event Analyzer → FCM for push notifications.

---

## Current Position

**Phase:** 1 — Foundation
**Plan:** 2 of 3 complete (01-02 done; 01-01 still pending)
**Status:** Daemon skeleton (01-02) complete; auth middleware (01-03) previously completed; 01-01 (tmux socket) still needed

```
Progress: [ Phase 1 ][ Phase 2 ][ Phase 3 ][ Phase 4 ][ Phase 5 ][ Phase 6 ]
           ░░░░░░░░░░  ░░░░░░░░░  ░░░░░░░░░  ░░░░░░░░░  ░░░░░░░░░  ░░░░░░░░░
```

---

## Phase Summary

| Phase | Goal | Status |
|-------|------|--------|
| 1. Foundation | tmux socket validated, daemon skeleton, auth middleware | Not started |
| 2. Session REST API | Full session lifecycle CRUD with persistence | Not started |
| 3. PTY Streaming | Binary WebSocket PTY stream, input, resize | Not started |
| 4. Events & Notifications | Structured events, FCM push, openclaw API access | Not started |
| 5. Flutter Mobile Client | Session list, terminal view, notifications, reconnect, multi-session | Not started |
| 6. Integration & Hardening | Race-clean, zombie-free, permission-verified, Tailscale-isolated | Not started |

---

## Performance Metrics

| Metric | Value |
|--------|-------|
| Requirements total | 22 |
| Requirements complete | 4 (AUTH-01, AUTH-02, AUTH-03, INFR-03) |
| Phases complete | 0 / 6 |
| Plans complete | 2 / 3 (Phase 1) |
| Phase 01-03 duration | 15 min (2 tasks, 5 files) |
| Phase 01-02 duration | 4 min (2 tasks, 5 files) |

## Accumulated Context

### Key Decisions

| Decision | Rationale | Outcome |
|----------|-----------|---------|
| Shared tmux socket via `/run/tmux-shared/opencode.sock` | Avoids cross-user PTY permission hell; group `ocgateway` owns the socket directory | Pending validation |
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

### Critical Prerequisites (Phase 1)

- **openclaw container UID unknown** — must be resolved before Phase 1 implementation to configure group membership (`ocgateway`)
- **Target Linux distro + tmux version** — confirm `/run` is tmpfs (systemd standard); confirm tmux ≥ 3.2 for `#{pane_tty}` query
- **Flutter target platforms (iOS vs Android)** — APNs entitlements (iOS) vs notification channels (Android) affect Phase 5 FCM implementation

### Pitfalls to Watch

1. **tmux socket directory permissions** — Test cross-user access *before* writing gateway code; silent failures possible
2. **WebSocket concurrent write panics** — Single writer goroutine per connection from day 1; never retrofit
3. **PTY window size** — Must send on connect AND on resize; `stty size` inside pane must match Flutter viewport
4. **FCM token expiry** — Flutter must push token on refresh; gateway must delete `UNREGISTERED` tokens on FCM error
5. **Zombie child processes** — Every `exec.Command().Start()` needs `cmd.Wait()` in a goroutine; test with 100 cycles

### Todos

- [ ] Resolve openclaw container UID before Phase 1 implementation begins
- [ ] Confirm target Linux distribution and tmux version
- [ ] Determine Flutter target platforms (iOS, Android, or both) before Phase 5 planning

### Blockers

*(none)*

---

## Session Continuity

### How to Resume

1. Read this STATE.md for current position
2. Read ROADMAP.md for phase structure and success criteria
3. Run `/gsd-plan-phase <N>` to plan the current phase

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
