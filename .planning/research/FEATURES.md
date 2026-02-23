# Feature Research

**Domain:** Remote terminal session gateway + mobile developer tool client
**Researched:** 2026-02-23
**Confidence:** HIGH (core terminal features), MEDIUM (mobile-specific patterns), MEDIUM (AI-agent gateway patterns)

---

## Comparable Products Analyzed

| Product | Type | Stars | Notes |
|---------|------|-------|-------|
| GoTTY | Web terminal gateway (Go) | 19.4k | Raw PTY over WebSocket, xterm.js client |
| ttyd | Web terminal gateway (C) | 11k | GoTTY successor, SSL, file transfer, multi-client |
| tmate | tmux fork, instant sharing | 6k | SSH-based pairing, read-only links |
| xterm.dart | Flutter terminal widget | 627 | Only serious Flutter PTY renderer |
| tmux control mode | tmux protocol | — | Machine-readable interface for tmux used by iTerm2 |

---

## Feature Landscape

### Table Stakes (Users Expect These)

Features users assume exist. Missing these = product feels incomplete.

| Feature | Why Expected | Complexity | Notes |
|---------|--------------|------------|-------|
| Session create / list / attach / stop | Core session lifecycle — without this there is no product | LOW | REST API wrapping `tmux new/ls/attach/kill`; table stakes from day one |
| Raw PTY stream to client | Interactive terminal is useless without it; GoTTY/ttyd/tmate all stream PTY | MEDIUM | WebSocket binary stream; client must buffer and forward to terminal widget |
| Terminal resize (SIGWINCH propagation) | Every terminal tool propagates window size; without it output wraps wrong | LOW | Client sends cols×rows on connect and on resize; gateway calls `tmux resize-pane` |
| Sessions persist without client connection | tmux's entire value proposition; explicitly in PROJECT.md requirements | LOW | Session lives in tmux server independently; gateway just manages the lifecycle |
| Bearer token auth (two principals) | API with no auth is unusable; openclaw needs a service token, human needs a user token | MEDIUM | JWT or opaque bearer tokens; two token classes with different permission scopes |
| Structured session events (SSE or WebSocket) | Without events, client must poll; every modern gateway uses push | MEDIUM | JSON events: `session_created`, `session_needs_input`, `session_completed`, `session_exited` |
| Session state visibility (running / idle / needs_input / exited) | User needs to know if session needs attention; core of the notification loop | MEDIUM | Gateway infers state from tmux output heuristics or opencode-specific patterns |
| Flutter terminal rendering (xterm.dart) | No other maintained Flutter terminal widget exists; this is the only option | MEDIUM | `xterm` package v4.0.0 (pub.dev, 232 likes, 182k downloads, MIT); accepts raw bytes, 60fps, mobile touch |

### Differentiators (Competitive Advantage)

Features that set the product apart. Not expected from a generic gateway, but high-value for this use case.

| Feature | Value Proposition | Complexity | Notes |
|---------|-------------------|------------|-------|
| FCM push notifications on session events | No comparable open-source terminal gateway does push to mobile; changes "check later" into "act now" | HIGH | Gateway → Firebase Admin SDK → FCM → Flutter `firebase_messaging` plugin; requires background isolate in Flutter for foreground/background/terminated states |
| Hybrid output model: raw PTY + structured events | Raw stream for interactive rendering; structured events for status/notifications — most tools do one or the other | MEDIUM | Two parallel channels: WebSocket binary for PTY bytes, WebSocket/SSE JSON for lifecycle events |
| Two-principal permission model | openclaw gets API-only access (no interactive attach); human gets full access — granular without user management | MEDIUM | Token type encoded in JWT claims; gateway enforces: service token cannot send keystrokes, can only read output and trigger session ops |
| Cross-user session access via shared tmux socket | Solves the hard problem of openclaw (different OS user) attaching to human's sessions without SSH | HIGH | Shared UNIX socket with group permission; gateway runs as socket owner; both users in shared group — this is the architectural moat |
| Session-scoped scrollback buffer access | Human on mobile can scroll back to see what opencode produced while away | MEDIUM | `tmux capture-pane -p -S -` captures full history; expose as REST endpoint; client fetches on reconnect |
| Reconnect with history replay | Client reconnects mid-session and sees what it missed | MEDIUM | Gateway buffers last N bytes of PTY output per session; sends on reconnect before live stream |
| Tailscale-native access (no TLS burden) | Gateway listens on Tailscale interface only; security offloaded; zero TLS config | LOW | Bind to Tailscale IP/interface at startup; no cert management |

### Anti-Features (Commonly Requested, Often Problematic)

Features to explicitly NOT build in v1.

| Feature | Why Requested | Why Problematic | Alternative |
|---------|---------------|-----------------|-------------|
| Web UI / browser terminal | "Just add a web view" seems easy | Doubles client surface; CSS terminal rendering (xterm.js) is separate from Flutter widget; splits maintenance; PROJECT.md explicitly out-of-scope | Use Flutter app for all human interaction; SSH + tmux for power-user access |
| Multi-user accounts / user management | "What if someone else wants to use it?" | Authentication, authorization, audit logging, user isolation in tmux — 10x scope increase | Two principals only: one human token, one openclaw service token |
| Session pause / resume (checkpoint/restore) | "Save session state" | CRIU-based process checkpointing is OS-kernel deep; rarely worth the complexity for a coding agent workflow | Sessions either persist (tmux keeps them alive) or are terminated; no intermediate state |
| opencode protocol parsing / semantic understanding | "Show me the AI's thinking" | opencode is a black box terminal process; parsing its internal state creates tight coupling to a specific opencode version | Treat opencode as opaque; use heuristic pattern matching on PTY output to detect `needs_input` / `completed` states if needed |
| File transfer (ZMODEM/trzsz) | ttyd has it; "download session output" seems useful | Complex protocol; mobile file handling is platform-specific; not needed for coding agent supervision | Use `tmux capture-pane` REST endpoint for text output; copy-paste in Flutter terminal widget |
| Read-only viewer links / session sharing | tmate does this; "share with team" | Adds anonymous access surface; multi-viewer scaling; out of scope for 2-principal model | openclaw can already read session output via its service token; no other sharing needed in v1 |
| Session recording / replay (asciinema) | "Record what the AI did" | Substantial storage and playback complexity; different from live streaming | Log structured events; capture-pane provides snapshot; scrollback buffer covers recent history |

---

## Feature Dependencies

```
[Auth: Token validation]
    └──required by──> [Session API: CRUD]
                          └──required by──> [PTY stream: WebSocket]
                          └──required by──> [Structured events: WebSocket/SSE]
                          └──required by──> [Scrollback buffer access: REST]

[Session persistence: tmux lifecycle]
    └──required by──> [Reconnect with history replay]
    └──required by──> [FCM push notifications]

[Structured session events]
    └──required by──> [FCM push notifications]
                          └──required by──> [Flutter firebase_messaging integration]

[PTY stream: WebSocket]
    └──required by──> [Flutter xterm.dart rendering]
    └──required by──> [Terminal resize (SIGWINCH)]

[Shared tmux socket: group permissions]
    └──required by──> [Cross-user access: openclaw]

[Two-principal token model]
    └──enhances──> [Session API: permission scoping per token class]
```

### Dependency Notes

- **Auth required by everything**: No token validation = no safe API; implement first.
- **Structured events required before FCM**: Gateway must know session state changed before it can push; event emission and FCM push are sequential.
- **Shared tmux socket required before openclaw integration**: openclaw cannot attach to sessions until the socket permission model is in place. Can test with single-user first, then validate cross-user.
- **xterm.dart rendering independent of events**: Terminal stream works without structured events; can ship mobile viewing before push notifications.

---

## MVP Definition

### Launch With (v1)

Minimum viable product — sufficient to replace ad-hoc SSH + tmux access.

- [ ] **Auth: bearer token (two principals)** — without auth the API is not safely exposable on Tailscale
- [ ] **Session lifecycle API (create, list, attach, stop)** — core CRUD; useless without this
- [ ] **Raw PTY WebSocket stream** — interactive terminal is the whole point
- [ ] **Terminal resize** — broken output without it; trivial to add
- [ ] **Session persistence (tmux keeps sessions alive)** — sessions survive client disconnect
- [ ] **Structured session events (WebSocket or SSE)** — needed for notifications; emit `needs_input` / `completed` / `exited`
- [ ] **FCM push notifications** — the killer feature; why you want a mobile app vs SSH
- [ ] **Flutter app: terminal view (xterm.dart)** — the client that makes this usable from phone
- [ ] **Flutter app: session list + start/stop controls** — minimum UI for session management
- [ ] **Shared tmux socket (group permissions)** — required for openclaw cross-user access

### Add After Validation (v1.x)

- [ ] **Scrollback buffer on reconnect** — trigger: users report losing context after disconnect
- [ ] **Session history / capture-pane endpoint** — trigger: users want to review what happened while away
- [ ] **openclaw service integration testing** — trigger: openclaw actively using the API; validate permission scoping works

### Future Consideration (v2+)

- [ ] **Scrollback search** — why defer: complex UI, low urgency vs other features
- [ ] **Multiple sessions open simultaneously in Flutter** — why defer: tab/split management in mobile UX is non-trivial
- [ ] **Session templates / startup scripts** — why defer: no validated need yet; add when users repeat same setup

---

## Feature Prioritization Matrix

| Feature | User Value | Implementation Cost | Priority |
|---------|------------|---------------------|----------|
| Auth (two-principal bearer token) | HIGH | LOW | P1 |
| Session lifecycle API | HIGH | LOW | P1 |
| Raw PTY WebSocket | HIGH | MEDIUM | P1 |
| Terminal resize | HIGH | LOW | P1 |
| Session persistence via tmux | HIGH | LOW | P1 |
| Structured session events | HIGH | MEDIUM | P1 |
| FCM push notifications | HIGH | HIGH | P1 |
| Flutter terminal view (xterm.dart) | HIGH | MEDIUM | P1 |
| Flutter session list/controls | HIGH | LOW | P1 |
| Shared tmux socket (group perms) | HIGH | LOW | P1 |
| Scrollback buffer / history replay | MEDIUM | MEDIUM | P2 |
| Capture-pane REST endpoint | MEDIUM | LOW | P2 |
| Two-principal permission scoping (send-keys blocked for service token) | MEDIUM | LOW | P2 |
| Session recording | LOW | HIGH | P3 |
| Web UI | LOW | HIGH | P3 |

**Priority key:**
- P1: Must have for launch
- P2: Should have, add when possible
- P3: Nice to have, future consideration

---

## Competitor Feature Analysis

This product's closest analogues are GoTTY/ttyd (terminal-over-network), tmate (terminal sharing), and iTerm2 control mode (programmatic tmux client). None covers the same use case.

| Feature | GoTTY/ttyd | tmate | iTerm2 control mode | Our Approach |
|---------|------------|-------|---------------------|--------------|
| Session persistence | No (process exits on disconnect) | No | Tmux native | Yes — tmux keeps sessions alive; gateway manages lifecycle |
| Push notifications | No | No | No | Yes — FCM via Firebase Admin SDK |
| Mobile native client | No (web browser) | No (SSH) | No (macOS only) | Yes — Flutter app with xterm.dart |
| Two-principal auth | No (basic auth only) | No (SSH keys) | N/A (local) | Yes — human token + service token with scoped permissions |
| Programmatic/service access | No (UI only) | No | Yes (iTerm2 only) | Yes — openclaw uses same API with service token |
| Structured session events | No | No | Yes (control mode) | Yes — JSON events for all session lifecycle changes |
| Cross-user session sharing | No | Via SSH | N/A | Yes — shared tmux socket with group permissions |

---

## Flutter Terminal Rendering: xterm.dart

**Confidence:** HIGH (verified via pub.dev official package page and GitHub)

`xterm` package (v4.0.0, pub.dev) is the **only production-ready Flutter terminal emulator** available:
- 60fps rendering via Flutter's Canvas API
- Full VT100/VT220/xterm-256color escape sequence support
- Mobile touch support (v3.0.0+): virtual keyboard, IME, gesture input
- Frontend-independent core: `Terminal()` object processes bytes; `TerminalView()` renders
- Connects to PTY stream: `terminal.write(bytes)` to push output; `terminal.onOutput` callback for user input
- 627 GitHub stars, 182k pub.dev downloads, last release Feb 2024

**Integration pattern for this project:**
```
WebSocket receives binary PTY bytes
    → terminal.write(bytes)  // feeds xterm.dart core
    → TerminalView renders on screen

User types in TerminalView
    → terminal.onOutput callback fires
    → WebSocket sends bytes to gateway
    → gateway forwards to tmux pane via send-keys or PTY write
```

**No viable alternative exists** in Flutter ecosystem. flutter_pty exists for local PTY spawning but is not a terminal *renderer*. Building a custom VT100 parser is months of work. Use xterm.dart.

---

## Sources

- GoTTY (github.com/yudai/gotty) — terminal-over-WebSocket, architecture reference — HIGH confidence
- ttyd (github.com/tsl0922/ttyd) — GoTTY successor, feature comparison reference — HIGH confidence
- tmate (github.com/tmate-io/tmate) — tmux-based terminal sharing — HIGH confidence
- tmux control mode wiki (github.com/tmux/tmux/wiki/Control-Mode) — authoritative tmux programmatic interface — HIGH confidence
- xterm (pub.dev/packages/xterm) — Flutter terminal widget, official pub.dev page — HIGH confidence
- firebase_messaging (pub.dev/packages/firebase_messaging) — FCM Flutter plugin, official FlutterFire — HIGH confidence
- kanvibe (github.com/rookedsysc/kanvibe) — analogous AI agent + tmux session manager (different approach, browser-based) — MEDIUM confidence
- ocgw PROJECT.md — product requirements — authoritative

---
*Feature research for: Remote terminal session gateway + Flutter mobile client*
*Researched: 2026-02-23*
