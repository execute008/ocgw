# Stack Research

**Domain:** Go daemon — tmux gateway with PTY streaming, WebSocket API, FCM push, cross-user shared tmux
**Researched:** 2026-02-23
**Confidence:** HIGH (all primary choices verified against official GitHub releases and pkg.go.dev)

---

## Recommended Stack

### Core Technologies

| Technology | Version | Purpose | Why Recommended |
|------------|---------|---------|-----------------|
| Go | 1.26.0 (current), min 1.22 | Runtime | As constrained. 1.26 released 2026-02-10. Single binary, first-class PTY/process/goroutine support. 1.22+ required for go-chi v5.2.5 minimum constraint. |
| `net/http` (stdlib) | Go stdlib | HTTP server | No external dependency. Upgraded Go 1.22+ HTTP mux handles URL params without chi if desired; chi adds middleware ergonomics on top without lock-in. |
| `go-chi/chi` | v5.2.5 | HTTP router + middleware | Lightweight, net/http compatible, zero external deps beyond stdlib. Composable middleware stack (JWT auth, logging, recovery). 21k stars, Feb 2026 release. Gin is heavier; chi gives stdlib routing semantics without framework coupling. |
| `coder/websocket` | v1.8.14 | WebSocket server | Actively maintained fork of nhooyr/websocket (transferred Sep 2024). Zero deps, full context.Context support, zero-alloc reads/writes, autobahn-compliant. Gorilla is 190k users but no concurrent writes; coder/websocket is the modern replacement. |
| `creack/pty` | v1.1.24 | PTY creation and streaming | The definitive Go PTY library. 25k dependent projects, used by every major Go terminal tool (Docker, Coder, etc.). Provides `Start()`, `StartWithSize()`, `Setsize()` — everything needed to launch a process under a PTY and stream its output as raw bytes. |
| `golang-jwt/jwt` | v5.3.1 | JWT token auth | Community fork of the original dgrijalva/jwt-go. 8.9k stars, 72k dependents, Jan 2026 release. v5 has strict validation improvements. The standard choice for Go JWT. |
| `firebase/firebase-admin-go` | v4.19.0 | FCM push notifications | Official Firebase SDK by Google. The only authoritative path to FCM v1 API (legacy FCM HTTP API deprecated). Supports `messaging.SendEachForMulticast`, data/notification messages, topic/condition routing. Jan 2026 release. |

### Supporting Libraries

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `appleboy/go-fcm` | v1.2.7 | Lightweight FCM-only wrapper around firebase-admin-go | Alternative to firebase-admin-go when you want a smaller API surface. Wraps `firebase.google.com/go/v4/messaging`. Use if you want simpler sendMessage call ergonomics without full Admin SDK. |
| `go-chi/jwtauth` | latest v5 compat | JWT middleware for chi | Extracts and validates JWT from Authorization header as chi middleware. Avoids hand-rolling auth middleware. |
| `golang.org/x/term` | stdlib-adjacent | Terminal raw mode | Required alongside creack/pty for PTY stdin relay (MakeRaw, Restore). Already seen in creack/pty Shell example. |
| `os/exec` + `bufio` | stdlib | tmux control mode | No library needed. Spawn `tmux -S /run/tmux-shared/default.sock` as a subprocess with control mode (`-C`). Parse line-prefixed output. This is the correct approach — tmux control mode is a simple line protocol. |
| `encoding/json` | stdlib | JSON event serialization | Structured JSON events for session status. No external library needed; stdlib encoding/json is fine for this event volume. |
| `log/slog` | stdlib (Go 1.21+) | Structured logging | Official structured logging since Go 1.21. No external logging library needed for a daemon at this scale. |
| `sync`, `context` | stdlib | Concurrency primitives | goroutine lifecycle, cancellation, session fan-out to multiple WebSocket clients. |

### Development Tools

| Tool | Purpose | Notes |
|------|---------|-------|
| `go build -o gateway .` | Single binary build | Cross-compile with `GOARCH=amd64 GOOS=linux`. Deploy as systemd unit. |
| `golangci-lint` | Linting | Standard Go linter aggregator. Run `golangci-lint run`. |
| `air` | Hot reload for dev | `github.com/air-verse/air` — live reload during development. |
| `tmux` (system) | Shared server backend | Installed as system package. Gateway invokes it via subprocess, not as a library. |
| `systemd` (system) | Daemon management | Unit file runs gateway as `exe008`, with `SupplementaryGroups=tmuxshared` for socket access. |

---

## Cross-User Shared tmux Socket Setup

This is the key infrastructure concern. The standard approach is a **named socket with group permissions**:

### Setup (one-time, as root or sudo)

```bash
# Create shared group
groupadd tmuxshared

# Add gateway user and openclaw container user to group
usermod -aG tmuxshared exe008
usermod -aG tmuxshared <openclaw-container-user>

# Create socket directory owned by exe008, group-accessible
mkdir -p /run/tmux-shared
chown exe008:tmuxshared /run/tmux-shared
chmod 2770 /run/tmux-shared   # setgid: new files inherit group
```

### Starting the shared tmux server (as exe008)

```bash
# Gateway starts the server if not running, or attaches to existing
tmux -S /run/tmux-shared/default.sock new-session -d -s main
# Socket permissions: 0660 by default, readable by tmuxshared group
```

### How the gateway manages sessions

The gateway does NOT use a tmux Go library. It shells out to `tmux` with the `-S` socket flag:

```go
// Create session
exec.Command("tmux", "-S", socketPath, "new-session", "-d", "-s", sessionID, "-x", "220", "-y", "50", "--", "opencode").Run()

// Control mode — parse session events
cmd := exec.Command("tmux", "-S", socketPath, "-C", "attach-session", "-t", sessionID)
// Read cmd.Stdout line-by-line: "%output ...", "%session-changed ...", etc.

// List sessions
exec.Command("tmux", "-S", socketPath, "list-sessions", "-F", "#{session_name}:#{session_created}:#{session_attached}").Output()

// Kill session
exec.Command("tmux", "-S", socketPath, "kill-session", "-t", sessionID).Run()
```

### Why no tmux Go library

No mature, maintained Go library for tmux control mode exists (the `adrg/go-tmux` repo returned 404). The tmux control mode protocol (`-C` flag) is a simple line-prefixed text protocol — spawn a subprocess, parse stdout. This is what Coder's `coder/coder` project does. Shell-out is the correct, documented, cross-version-compatible approach.

### PTY streaming from tmux panes

For interactive PTY access (the raw terminal stream), use `creack/pty` to spawn a `tmux attach-session` command under a PTY:

```go
cmd := exec.Command("tmux", "-S", socketPath, "attach-session", "-t", sessionID)
ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 220})
// Stream ptmx bytes -> WebSocket binary frames -> Flutter xterm widget
```

This gives the Flutter client a raw VT100/xterm byte stream suitable for terminal rendering.

---

## Installation

```bash
# Initialize module (Go 1.26)
go mod init github.com/execute008/ocgw

# Core dependencies
go get github.com/go-chi/chi/v5@v5.2.5
go get github.com/coder/websocket@v1.8.14
go get github.com/creack/pty@v1.1.24
go get github.com/golang-jwt/jwt/v5@v5.3.1
go get firebase.google.com/go/v4@v4.19.0

# Optional: JWT chi middleware
go get github.com/go-chi/jwtauth/v5@latest
```

---

## Alternatives Considered

| Recommended | Alternative | When to Use Alternative |
|-------------|-------------|-------------------------|
| `coder/websocket` v1.8.14 | `gorilla/websocket` v1.5.3 | gorilla is acceptable if you have existing code using it (190k users). Last release Jun 2024, no concurrent writes support — accept this limitation or serialize writes yourself. For new code, coder/websocket is strictly better. |
| `coder/websocket` | `gobwas/ws` | If you need sub-millisecond event-driven WebSocket at >100k concurrent connections. Overkill for this use case (max 2 principals). |
| `firebase/firebase-admin-go` v4.19.0 | `appleboy/go-fcm` v1.2.7 | go-fcm wraps firebase-admin-go with a cleaner API. Use it instead if you want less boilerplate — it's the same underlying calls, just a thinner wrapper. Both are fine; firebase-admin-go is the official SDK if you ever need other Firebase features. |
| `tmux` via `os/exec` | `github.com/nicholasgasior/gsfmt` or similar | No viable alternative — no maintained Go tmux library exists. Shell-out is the ecosystem standard. |
| `golang-jwt/jwt` v5 | `lestrrat-go/jwx` v2 | jwx is better if you need JWKS endpoint or multiple algorithms. For this project (two static shared secrets — human token + service token), jwt/v5 is sufficient and simpler. |
| `go-chi/chi` v5 | `net/http` stdlib (Go 1.22+ mux) | Go 1.22's enhanced ServeMux handles `{param}` patterns. Acceptable alternative. Use chi if you want middleware composition; use stdlib if you want zero deps. Either works. |
| `log/slog` (stdlib) | `uber-go/zap` | zap if sub-microsecond logging matters (high-throughput services). For a daemon handling 2 principals, slog is correct — no external dependency. |

---

## What NOT to Use

| Avoid | Why | Use Instead |
|-------|-----|-------------|
| `golang.org/x/net/websocket` | Officially deprecated. See golang/go#18152. Not RFC 6455 compliant. | `coder/websocket` |
| `dgrijalva/jwt-go` | Abandoned since 2020, security vulnerabilities, no module support. | `golang-jwt/jwt/v5` |
| FCM Legacy HTTP API (server key) | Google deprecated HTTP Legacy API. FCM v1 API is the replacement; all libraries now use it via OAuth2 service account credentials. | `firebase/firebase-admin-go` v4 messaging package |
| Gin framework | Heavier than needed, custom `gin.Context` incompatible with stdlib net/http middleware ecosystem. For a daemon with few routes, chi + stdlib is simpler. | `go-chi/chi` + `net/http` |
| Per-user tmux servers | Cross-user access requires socket sharing. Per-user servers mean the openclaw container can't access exe008's sessions without privilege escalation or SSH tunneling. | Shared socket with group permissions |
| PTY over tmux control mode only | tmux control mode (`-C`) gives structured events but NOT raw PTY byte stream. Raw bytes require attaching via PTY. Use control mode for lifecycle events, PTY attach for streaming. | Two separate connections: control mode + PTY attach |

---

## Stack Patterns by Variant

**If openclaw needs API-only access (no PTY streaming):**
- Use HTTP REST endpoints only (JSON events)
- No WebSocket needed for openclaw — it's programmatic, not interactive
- WebSocket PTY stream is human-only (Flutter app)

**If session persistence across gateway restarts is needed:**
- Shared tmux socket means sessions survive gateway crashes automatically — tmux server keeps running
- Gateway reconnects to existing server on startup via `tmux -S <socket> list-sessions`
- No database needed for session state in v1

**If Tailscale mTLS is desired:**
- Tailscale handles TLS; gateway listens only on Tailscale interface (`ts.Dial` or bind to `100.x.x.x`)
- No TLS cert management needed in the gateway itself
- Auth is still JWT — Tailscale identity is network-layer, JWT is application-layer

---

## Version Compatibility

| Package | Compatible With | Notes |
|---------|-----------------|-------|
| `firebase.google.com/go/v4@v4.19.0` | Go 1.23, 1.24 (officially tested), 1.26 works | Firebase Admin officially tests against last 2 Go releases. 1.26 not yet listed but Go maintains backward compat. |
| `coder/websocket@v1.8.14` | Go 1.21+ | From go.mod: `go 1.21`. Works on 1.26. |
| `go-chi/chi/v5@v5.2.5` | Go 1.22+ | v5.2.5 release notes explicitly bump minimum to 1.22. |
| `golang-jwt/jwt/v5@v5.3.1` | Go 1.21+ | Aligned with Go version support policy. |
| `creack/pty@v1.1.24` | Go 1.13+, Linux/macOS/BSD | Linux only needed here. v1.1.24 is latest stable (Oct 2024). Note: v2 tag exists on pkg.go.dev but is not released — use v1.1.24. |

---

## Sources

- `coder/websocket` — https://github.com/coder/websocket — version v1.8.14, Sep 2025
- `creack/pty` — https://github.com/creack/pty + https://pkg.go.dev/github.com/creack/pty — version v1.1.24, Oct 2024
- `gorilla/websocket` — https://github.com/gorilla/websocket — version v1.5.3, Jun 2024 (for comparison)
- `golang-jwt/jwt` — https://github.com/golang-jwt/jwt/releases/tag/v5.3.1 — Jan 2026
- `firebase/firebase-admin-go` — https://github.com/firebase/firebase-admin-go/releases/tag/v4.19.0 — Jan 2026
- `appleboy/go-fcm` — https://github.com/appleboy/go-fcm — v1.2.7, Dec 2025
- `go-chi/chi` — https://github.com/go-chi/chi/releases/tag/v5.2.5 — Feb 2026
- Go release history — https://go.dev/doc/devel/release — Go 1.26.0 released 2026-02-10

---
*Stack research for: Go tmux gateway daemon with PTY streaming, WebSocket, FCM push, cross-user shared tmux*
*Researched: 2026-02-23*
