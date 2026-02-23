# Architecture Research

**Domain:** Go-based tmux session gateway (PTY streaming + REST/WebSocket API)
**Researched:** 2026-02-23
**Confidence:** HIGH (core Go/tmux patterns), MEDIUM (cross-user socket specifics, FCM integration path)

---

## Standard Architecture

### System Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                        Remote Clients                                │
│  ┌──────────────────┐              ┌──────────────────────────────┐  │
│  │  Flutter Mobile  │              │  openclaw (container, uid2)  │  │
│  │  (Tailscale IP)  │              │  (Tailscale IP)              │  │
│  └────────┬─────────┘              └──────────────┬───────────────┘  │
│           │  WebSocket (PTY stream + events)       │ REST + WebSocket │
└───────────┼───────────────────────────────────────┼──────────────────┘
            │                                       │
            ▼                                       ▼
┌─────────────────────────────────────────────────────────────────────┐
│                    ocgw (exe008 user)                    │
│  ┌─────────────┐  ┌──────────────┐  ┌───────────────────────────┐   │
│  │ HTTP Server │  │   Auth       │  │   Session Manager         │   │
│  │ (net/http)  │  │  Middleware  │  │ (create/list/stop/attach) │   │
│  └──────┬──────┘  └──────┬───────┘  └────────────┬──────────────┘   │
│         │                │                        │                  │
│  ┌──────▼────────────────▼────────────────────────▼──────────────┐   │
│  │                    Core Router / Dispatcher                    │   │
│  └───────────────────────────────────────────────────────────────┘   │
│         │                       │                    │               │
│  ┌──────▼──────┐   ┌────────────▼─────────┐  ┌──────▼─────────────┐  │
│  │  REST API   │   │  WebSocket Hub       │  │  Event Bus         │  │
│  │  Handler   │   │  (per-session rooms) │  │  (session events)  │  │
│  └─────────────┘   └────────────┬─────────┘  └──────┬─────────────┘  │
│                                 │                   │                │
│  ┌──────────────────────────────▼───────────────────▼──────────────┐  │
│  │                      PTY Reader / Broadcaster                    │  │
│  │        (goroutine per session: reads pty, fans out to clients)  │  │
│  └───────────────────────────────────────────────────────────────┘   │
│                                 │                                    │
│  ┌──────────────────────────────▼───────────────────────────────┐    │
│  │               tmux Control Interface                          │    │
│  │  (exec: tmux -S /run/tmux-shared/opencode.sock <command>)   │    │
│  └──────────────────────────────────────────────────────────────┘    │
│                                                                      │
│  ┌─────────────────────────────────────────────┐  ┌──────────────┐   │
│  │              Notification Service           │  │  State Store │   │
│  │  (appleboy/go-fcm → FCM → Flutter device)  │  │  (in-memory) │   │
│  └─────────────────────────────────────────────┘  └──────────────┘   │
└─────────────────────────────────────────────────────────────────────┘
            │
            ▼
┌─────────────────────────────────────────────────────────────────────┐
│              Shared tmux Server (group socket)                       │
│  Socket: /run/tmux-shared/opencode.sock  (group: ocgateway)         │
│                                                                      │
│  ┌──────────────────┐  ┌──────────────────┐  ┌──────────────────┐   │
│  │  tmux session A  │  │  tmux session B  │  │  tmux session N  │   │
│  │  (opencode run)  │  │  (opencode run)  │  │  (opencode run)  │   │
│  └──────────────────┘  └──────────────────┘  └──────────────────┘   │
└─────────────────────────────────────────────────────────────────────┘
```

---

## Component Boundaries

| Component | Responsibility | Communicates With | Notes |
|-----------|---------------|-------------------|-------|
| **HTTP Server** (`net/http`) | Accept TCP connections, route HTTP/WebSocket upgrades | Auth Middleware, REST Handlers, WS Hub | Listens on Tailscale interface; no TLS needed |
| **Auth Middleware** | Validate JWT (human) or static bearer token (openclaw); attach principal to context | HTTP Server, all handlers | `golang-jwt/jwt/v5`; two token types, different permission sets |
| **REST API Handler** | CRUD for sessions: create, list, get, stop; FCM token registration | Session Manager, Notification Service | Synchronous request/response |
| **WebSocket Hub** | Manage per-session subscriber sets; route PTY bytes + JSON events to connected clients | PTY Broadcaster, REST handler for upgrade | One Hub per session; clients join/leave as connections open/close |
| **Session Manager** | Track active sessions (ID→tmux session name, status, metadata); exec tmux commands via `tmux -S <socket>` | tmux Control Interface, Event Bus | In-memory map + mutex; no external DB in v1 |
| **tmux Control Interface** | Execute tmux subcommands (`new-session`, `kill-session`, `send-keys`, `pipe-pane`) against shared socket | Session Manager, PTY Reader | Thin wrapper around `os/exec`; socket path configurable |
| **PTY Reader / Broadcaster** | Read raw bytes from `tmux pipe-pane`; fan out to WebSocket Hub + Event Bus | WebSocket Hub, Event Bus | Goroutine per session; uses `io.Pipe` or channel-based fan-out |
| **Event Bus** | Convert raw PTY output + process signals into structured JSON events (session_started, needs_input, completed) | PTY Broadcaster, Notification Service, WebSocket Hub | Simple in-process pub/sub using channels |
| **Notification Service** | Send FCM push notifications when session events require human attention | Event Bus, FCM API | `appleboy/go-fcm` v1.2.7; fire-and-forget with error logging |
| **State Store** | In-memory session registry (ID, name, status, client subscriptions, FCM tokens) | Session Manager, Auth Middleware | `sync.RWMutex`-guarded map; no persistence in v1 |

---

## Cross-User tmux Socket Architecture

### The Problem

tmux stores its server socket under `TMUX_TMPDIR` or `/tmp/tmux-<UID>/`. A socket owned by `exe008` (uid 1000) is not readable by the openclaw container user (uid 2000). Without solving this, openclaw cannot issue tmux commands directly.

### The Solution: Shared Group Socket

**Confidence: HIGH** (verified against tmux man page — `-S` flag accepts arbitrary path; `server-access` command added in tmux 3.2+)

```
Setup (one-time, as root or via systemd service):
  groupadd ocgateway
  usermod -aG ocgateway exe008
  usermod -aG ocgateway <openclaw-uid>
  mkdir -p /run/tmux-shared
  chown exe008:ocgateway /run/tmux-shared
  chmod 2770 /run/tmux-shared        # setgid so new files inherit group

Gateway starts tmux server:
  tmux -S /run/tmux-shared/opencode.sock new-session -d -s init
  # Socket created with group ocgateway, permissions 660

All tmux commands from gateway:
  tmux -S /run/tmux-shared/opencode.sock <subcommand>
```

Key properties:
- **Single tmux server** — all sessions in one server process, accessible via the shared socket
- **Gateway is sole session creator** — openclaw never calls tmux directly; it calls the gateway REST API, which calls tmux
- **Socket path is configurable** — passed as startup flag to the gateway binary; default `/run/tmux-shared/opencode.sock`
- **Group permission, not world-readable** — socket has mode `660`, group `ocgateway`; only enrolled users access it

### tmux -S vs -L

Use `-S <full-path>` (not `-L <name>`) because:
- `-L` creates sockets under `TMUX_TMPDIR/tmux-<UID>/` — still UID-scoped
- `-S` accepts any absolute path, allowing `/run/tmux-shared/` which is group-owned

---

## Data Flow

### Flow 1: Session Creation

```
Client (Flutter or openclaw)
  → POST /sessions  {command, persist, name}
  → Auth Middleware validates JWT/token
  → REST Handler → Session Manager
      → exec: tmux -S <socket> new-session -d -s <id> -x 220 -y 50 -- opencode <args>
      → Session Manager records: {id, tmux_name, status: "running", created_at}
  → Start PTY Reader goroutine for this session
      → exec: tmux -S <socket> pipe-pane -t <id> -o 'cat >> /proc/self/fd/1'
        OR: open tmux pty directly via /dev/pts/N after querying tmux list-panes
  ← 201 Created {session_id, status, ws_url}
```

### Flow 2: PTY Streaming (tmux → gateway → clients)

```
tmux pane (opencode process writes to pty)
    ↓  (raw terminal bytes)
PTY Reader goroutine
  [reads from tmux pipe-pane stdout pipe OR /dev/pts/N]
    ↓  ([]byte chunks, ~4KB)
Fan-out goroutine
    ├──→ WebSocket Hub (session room)
    │       ├──→ Flutter client WebSocket (BinaryMessage)
    │       └──→ openclaw client WebSocket (BinaryMessage)
    └──→ Event Analyzer goroutine
            → pattern matching on output bytes
            → emit structured event if pattern matched
```

**Two strategies for reading tmux pane output** (confidence: MEDIUM — verify tmux version):

Option A — `pipe-pane` (preferred, no PTY needed by gateway):
```bash
tmux -S <sock> pipe-pane -t <session>:<window>.<pane> \
  -o 'cat >> <named_pipe>'
```
Gateway reads the named pipe. Low coupling — no pty device access needed.

Option B — Direct PTY device (`/dev/pts/N`):
```bash
pts=$(tmux -S <sock> display -p -t <session> '#{pane_tty}')
# pts = /dev/pts/3
```
Gateway opens that file for reading. More direct but requires read permission on the pts device (usually owned by the tmux session user — fine since gateway runs as `exe008`, same user that started the sessions).

**Recommendation: Option B for reading** (direct, no pipe management), **`send-keys` for writing**:
```go
// Read output
ptsPath := tmuxDisplayPTY(sessionID)   // "#{pane_tty}"
f, _ := os.Open(ptsPath)               // read-only
go io.Copy(fanOutWriter, f)

// Write input
exec.Command("tmux", "-S", sockPath, "send-keys", "-t", sessionID, input, "").Run()
```

### Flow 3: Structured Event Emission

```
Event Analyzer goroutine
  receives []byte from PTY fan-out
    ↓
  Pattern matching (configurable regexes):
    - "? " or prompt patterns → event: {type: "needs_input", session_id, ts}
    - process exit code detected → event: {type: "completed", exit_code, ts}
    - "error" patterns → event: {type: "error_detected", snippet, ts}
    ↓
Event Bus (buffered channel)
    ├──→ WebSocket Hub → clients (JSON TextMessage alongside binary PTY stream)
    └──→ Notification Service
            → if principal has FCM token registered:
                fcm.Send(ctx, &messaging.Message{Token: deviceToken, Data: eventMap})
```

### Flow 4: Client Input → tmux

```
Flutter/openclaw WebSocket connection
  → sends TextMessage: {"type":"input","data":"ls -la\n"}
  → WebSocket Hub dispatches to input handler
  → Session Manager:
      exec: tmux -S <sock> send-keys -t <id> "<data>" ""
      (empty key-name = no extra key; data already includes \n)
```

### Flow 5: Session Termination

```
Client → DELETE /sessions/{id}
  → Auth Middleware (requires owner or admin role)
  → Session Manager:
      exec: tmux -S <sock> kill-session -t <id>
      → update state: status = "stopped"
      → close PTY reader goroutine (context cancel)
      → notify WebSocket Hub: close all subscribers
      → emit event: {type: "stopped"}
  ← 204 No Content
```

---

## Recommended Project Structure

```
cmd/
└── gateway/
    └── main.go              # entrypoint, flag parsing, service wiring

internal/
├── auth/
│   ├── middleware.go        # JWT + static token validation
│   └── principals.go        # Principal type (human vs openclaw), permissions
│
├── session/
│   ├── manager.go           # Session CRUD, state map, mutex
│   ├── tmux.go              # tmux command wrappers (exec -S socket)
│   └── types.go             # Session struct, Status enum
│
├── pty/
│   ├── reader.go            # Goroutine: reads pane output, writes to fan-out
│   └── fanout.go            # Fan-out writer: distributes []byte to subscribers
│
├── events/
│   ├── bus.go               # In-process pub/sub (buffered channels)
│   ├── analyzer.go          # Pattern matching: raw bytes → structured events
│   └── types.go             # Event types: SessionEvent, EventType enum
│
├── ws/
│   ├── hub.go               # Per-session WebSocket subscriber set
│   ├── handler.go           # HTTP upgrade, read loop (input), write loop (output)
│   └── message.go           # Message framing: binary PTY vs JSON event envelope
│
├── api/
│   ├── router.go            # Route registration (net/http ServeMux or chi)
│   ├── sessions.go          # REST handlers: CRUD sessions
│   ├── notifications.go     # FCM token registration endpoint
│   └── errors.go            # HTTP error helpers
│
├── notify/
│   └── fcm.go               # FCM client wrapper (appleboy/go-fcm)
│
└── config/
    └── config.go            # Config struct: socket path, listen addr, JWT secret, etc.
```

### Structure Rationale

- **`internal/`**: prevents external importers; gateway is a single-binary application
- **`session/` vs `pty/`**: session lifecycle (tmux commands) is separate from output streaming (goroutines + fan-out) — different change rates
- **`events/` separate from `pty/`**: raw bytes and structured events have different consumers; decoupling allows event logic to change without touching streaming
- **`ws/` separate from `api/`**: WebSocket connections have a different lifecycle model than REST handlers; mixing them creates concurrency confusion
- **`notify/`**: FCM is a leaf dependency; isolate it so it can be swapped or mocked in tests

---

## Architectural Patterns

### Pattern 1: Fan-Out Writer (PTY → N Clients)

**What:** A single goroutine reads the PTY; a fan-out dispatcher sends the same bytes to multiple subscribers without blocking the reader.

**When to use:** Any time one source (PTY pipe) must feed N consumers (WebSocket connections + event analyzer).

**Trade-offs:** Simple but requires careful backpressure — a slow client should be dropped, not block others.

```go
// Fan-out: non-blocking send to each subscriber
type FanOut struct {
    mu   sync.RWMutex
    subs map[string]chan []byte  // keyed by conn ID
}

func (f *FanOut) Broadcast(data []byte) {
    f.mu.RLock()
    defer f.mu.RUnlock()
    for id, ch := range f.subs {
        select {
        case ch <- append([]byte(nil), data...):  // copy data
        default:
            // subscriber is slow: drop or mark for eviction
            log.Printf("dropping slow subscriber %s", id)
        }
    }
}
```

### Pattern 2: Context-Scoped Session Goroutines

**What:** Each session has a `context.Context` with a cancel function. All goroutines for that session (PTY reader, event analyzer) receive the context and exit when it's cancelled.

**When to use:** Session lifecycle management — start/stop maps cleanly to context create/cancel.

**Trade-offs:** Straightforward; goroutine leaks become obvious when context isn't plumbed correctly.

```go
type Session struct {
    ID     string
    ctx    context.Context
    cancel context.CancelFunc
    // ...
}

func (m *Manager) StopSession(id string) error {
    s := m.get(id)
    s.cancel()   // signals all goroutines for this session to exit
    return m.tmux.KillSession(id)
}
```

### Pattern 3: Dual-Channel WebSocket (Binary PTY + JSON Events)

**What:** A single WebSocket connection carries two message types simultaneously: binary frames for raw PTY bytes, text frames for JSON-encoded structured events.

**When to use:** This system — avoids needing two separate WebSocket connections per session.

**Trade-offs:** Client must distinguish frame type (binary vs text). gorilla/websocket exposes `messageType` on each `ReadMessage()` — use this to demultiplex.

```go
// Server write loop
func writeLoop(conn *websocket.Conn, ptyCh <-chan []byte, eventCh <-chan SessionEvent) {
    for {
        select {
        case data := <-ptyCh:
            conn.WriteMessage(websocket.BinaryMessage, data)
        case event := <-eventCh:
            payload, _ := json.Marshal(event)
            conn.WriteMessage(websocket.TextMessage, payload)
        }
    }
}
```

### Pattern 4: Two-Principal Auth via Context

**What:** Auth middleware validates the token and attaches a `Principal` struct to the request context. Downstream handlers read the principal to check permissions — no direct token inspection outside the auth layer.

**When to use:** All requests; enforces single responsibility.

```go
type Principal struct {
    Kind        PrincipalKind   // Human | Openclaw
    Permissions []Permission
}

// middleware
func AuthMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        p, err := validateToken(r.Header.Get("Authorization"))
        if err != nil {
            http.Error(w, "unauthorized", 401)
            return
        }
        ctx := context.WithValue(r.Context(), principalKey, p)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
```

---

## Anti-Patterns

### Anti-Pattern 1: Per-Request tmux Exec for Output

**What people do:** Call `tmux capture-pane` on every WebSocket poll or REST request to get current output.

**Why it's wrong:** `capture-pane` returns a snapshot of the visible screen buffer, not a stream. It misses output that scrolled past. It's also expensive — each call forks a process. You cannot reconstruct a full session history from snapshots.

**Do this instead:** Open a continuous read from the PTY device or `pipe-pane` and stream bytes as they arrive. Cache the last N bytes in a ring buffer for late-joining clients.

### Anti-Pattern 2: Blocking Fan-Out (Sync Broadcast)

**What people do:** Call `conn.WriteMessage()` directly in the PTY reader goroutine, iterating over all connections synchronously.

**Why it's wrong:** One slow or unresponsive WebSocket client blocks the PTY reader, causing buffering pressure on the tmux pane output pipe. Eventually the pane blocks too.

**Do this instead:** Use buffered per-client channels. The PTY reader sends to channels non-blocking (drop or mark slow clients). Each client has its own write goroutine draining its channel.

### Anti-Pattern 3: Running tmux as Both User Accounts

**What people do:** Start one tmux server per user (`exe008` starts tmux normally, openclaw container attaches to it somehow).

**Why it's wrong:** tmux server sockets are UID-scoped by default. Cross-user access requires either root, `server-access` command (tmux 3.2+), or chmod hacks that break security. You end up with two tmux servers and no shared session namespace.

**Do this instead:** One tmux server, started by `exe008`, with a group-owned socket in `/run/tmux-shared/`. openclaw talks to the gateway API, which is the sole tmux client.

### Anti-Pattern 4: Storing FCM Tokens in tmux Environment

**What people do:** Store device tokens or auth state in tmux session/environment variables for convenience.

**Why it's wrong:** tmux environment is accessible to any process inside the session (opencode itself), and visible via `tmux show-environment`. This leaks credentials to the managed process.

**Do this instead:** Store FCM tokens in the gateway's in-memory State Store, keyed to the principal. Never expose them to tmux.

---

## Build Order (Dependency Graph)

Build these layers in order — each depends on the previous:

```
1. config/       — config struct, no dependencies
       ↓
2. auth/         — depends on: config (JWT secret), standard library (jwt/v5)
       ↓
3. session/      — depends on: config (socket path), os/exec (tmux commands)
   tmux.go          (tmux wrapper is stateless; test with mock exec)
       ↓
4. pty/          — depends on: session (PTY path lookup), os (file open)
       ↓
5. events/       — depends on: pty (fan-out input), channels only
       ↓
6. notify/       — depends on: events (event types), appleboy/go-fcm
       ↓
7. ws/           — depends on: pty (fan-out subscribe), events (event channel), auth (principal)
       ↓
8. api/          — depends on: auth, session, ws, notify
       ↓
9. cmd/gateway/  — wires all components; main()
```

**Phase implications:**
- Phases 1-3 (config, auth, session/tmux) can be built and tested without any network or PTY — pure process control
- Phase 4-5 (pty, events) require a running tmux server for integration tests
- Phase 6-7 (notify, ws) require external services (FCM, WebSocket client) — mock in unit tests
- Phase 8-9 is integration/E2E territory

---

## Integration Points

### External Services

| Service | Integration Pattern | Notes |
|---------|---------------------|-------|
| **tmux server** | `os/exec` — `tmux -S <sock> <subcommand>` | No Go library needed; tmux has a stable CLI. Control mode (`tmux -C`) is an alternative for higher-frequency interactions but adds complexity — avoid for v1 |
| **FCM** | `appleboy/go-fcm` v1.2.7 → Firebase HTTP v1 API | Uses Google ADC (service account JSON); fire-and-forget; log failures, don't block session |
| **Tailscale network** | Transparent — gateway binds to `ts0` interface IP | No code change needed; Tailscale handles encryption. `tailscale.IPAddresses()` can be used at startup to find the bind address |
| **Flutter client** | gorilla/websocket v1.5.3 server | Binary frames for PTY, text frames for JSON events; client must handle both |
| **openclaw** | Same WebSocket + REST API as Flutter, but different auth token | Principal type in context drives permission checks |

### Internal Boundaries

| Boundary | Communication | Notes |
|----------|---------------|-------|
| `api/` ↔ `ws/` | Direct function call at upgrade time; then channel-based | Handler upgrades connection and registers with Hub |
| `pty/` ↔ `ws/` | Buffered `chan []byte` per subscriber | Hub subscribes/unsubscribes from FanOut on connect/disconnect |
| `pty/` ↔ `events/` | Buffered `chan []byte` (same fan-out) | Event analyzer is just another subscriber |
| `events/` ↔ `notify/` | Buffered `chan SessionEvent` | Decoupled; notify can be disabled without affecting events |
| `session/` ↔ `pty/` | `session.Manager` calls `pty.StartReader(sessionID, ptsPath)` | Manager owns lifecycle; pty owns streaming |

---

## Scalability Considerations

This is a single-machine, two-principal system. Scalability concerns are operational, not distributed:

| Scale | Architecture Adjustments |
|-------|--------------------------|
| 1-10 sessions | Default — in-memory state, single binary, no persistence |
| 10-50 sessions | Add ring buffer (last 64KB) per session for late joiners; add `/healthz` endpoint for monitoring |
| 50+ sessions | PTY reader goroutine + fan-out per session means 50+ goroutines — fine for Go. Main limit is tmux server RAM (each session ~2MB). Consider session timeout/cleanup for idle sessions |

**First bottleneck:** FCM token delivery latency — fire-and-forget with retry is sufficient; don't block event processing on FCM response.

**Second bottleneck:** tmux `pipe-pane` overhead for very high-throughput sessions (e.g., opencode outputting megabytes/sec). Switch to direct `/dev/pts/N` reading if needed.

---

## Sources

- tmux man page (official): `-S` socket flag, `pipe-pane` command, `server-access` command — https://man7.org/linux/man-pages/man1/tmux.1.html (HIGH confidence)
- `github.com/creack/pty` v1.1.24 — PTY open/start/winsize API — https://pkg.go.dev/github.com/creack/pty (HIGH confidence, verified)
- `github.com/gorilla/websocket` v1.5.3 — WebSocket server, binary/text message types, concurrency model — https://pkg.go.dev/github.com/gorilla/websocket (HIGH confidence, verified)
- `github.com/appleboy/go-fcm` v1.2.7 — FCM HTTP v1 API wrapper — https://pkg.go.dev/github.com/appleboy/go-fcm (HIGH confidence, verified)
- `github.com/golang-jwt/jwt/v5` v5.3.1 — JWT parsing and validation — https://pkg.go.dev/github.com/golang-jwt/jwt/v5 (HIGH confidence, verified)
- Go standard library: `os/exec`, `context`, `sync`, `net/http` — all HIGH confidence
- tmux `-S` vs `-L` cross-user socket pattern: reasoning from tmux man page (HIGH confidence); specific `/run/tmux-shared/` path is a recommendation, not mandated (MEDIUM confidence — test with target OS `/run` tmpfs mount)

---

*Architecture research for: Go-based tmux session gateway*
*Researched: 2026-02-23*
