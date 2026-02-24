# Phase 3: PTY Streaming - Research

**Researched:** 2026-02-24
**Domain:** WebSocket-based PTY streaming (Go, coder/websocket, tmux, /dev/pts)
**Confidence:** HIGH

## Summary

Phase 3 connects the tmux session PTY to WebSocket clients, enabling real-time terminal I/O. The gateway reads raw bytes from the tmux pane's PTY device (`/dev/pts/N`), fans them out as binary WebSocket frames to all attached clients, and accepts input keystrokes and resize commands via JSON text frames. The decision to use direct PTY reading (not `capture-pane` or `pipe-pane`) is locked in STATE.md.

The `coder/websocket` library (already in go.mod at v1.8.12) natively supports concurrent writes — its `Write()` and `Writer()` methods internally serialize via a mutex (`writeFrameMu`), so multiple goroutines can call `c.Write()` concurrently without external locking. This eliminates the gorilla/websocket footgun of needing a single-writer goroutine. However, the coder/websocket chat example still uses a single-writer pattern with a buffered channel per subscriber for backpressure control, which remains the right architecture for fan-out.

**Primary recommendation:** Build a per-session `Streamer` that opens `/dev/pts/N` for reading, broadcasts to subscriber channels, and a per-connection write loop that drains the channel and calls `c.Write(ctx, websocket.MessageBinary, data)`. Use `send-keys -l` for input forwarding and `resize-pane -x -y` for resize.

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|-----------------|
| TERM-01 | Client receives raw PTY output as binary WebSocket frames | PTY reader goroutine reads `/dev/pts/N`, fans out via buffered channels, write loop sends `websocket.MessageBinary` frames |
| TERM-02 | Client can send keystrokes to a session via WebSocket | Read loop receives `MessageText` JSON `{"type":"input","data":"..."}`, forwards via `tmux send-keys -l -t <id> -- <data>` |
| TERM-03 | Terminal window size (cols×rows) propagated on connect and resize | Read loop receives `{"type":"resize","cols":N,"rows":N}`, calls `tmux resize-pane -t <id> -x <cols> -y <rows>` |
| SESS-03 | User can attach to existing session and receive live PTY output | `WS /sessions/{id}/stream` endpoint upgrades HTTP to WebSocket, subscribes client to session's fan-out |
</phase_requirements>

## Standard Stack

### Core
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `github.com/coder/websocket` | v1.8.12 | WebSocket server — accept, read, write binary/text frames | Already in go.mod; concurrent-write-safe; context-native; zero-alloc writes |
| `github.com/go-chi/chi/v5` | v5.2.5 | HTTP router — mounts WS upgrade endpoint alongside REST | Already in go.mod; already wired in main.go |
| `os` (stdlib) | - | Open `/dev/pts/N` for reading | Direct PTY device access; no external library needed |
| `os/exec` (stdlib) | - | `tmux send-keys`, `tmux resize-pane`, `tmux display-message` | All tmux interaction via existing `Executor.run()` |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `github.com/coder/websocket/wsjson` | (subpackage) | JSON read/write helpers for WebSocket | Could simplify reading JSON control messages from clients |
| `encoding/json` (stdlib) | - | Marshal/unmarshal control messages | For the text frame protocol (input, resize) |
| `context` (stdlib) | - | Cancellation propagation for PTY reader, write loops | Everywhere — session lifecycle → goroutine cleanup |
| `sync` (stdlib) | - | `sync.RWMutex` for subscriber map | Fan-out subscriber management |
| `log/slog` (stdlib) | - | Structured logging | Consistent with existing codebase pattern |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Direct `/dev/pts/N` read | `tmux pipe-pane` | pipe-pane avoids PTY device access but requires named pipe management, has buffering quirks, and is not a true live stream — STATE.md locks direct PTY |
| Direct `/dev/pts/N` read | `tmux capture-pane` polling | capture-pane returns screen snapshot only (no scrollback), mangles ANSI, expensive per-call fork — explicitly rejected in STATE.md |
| `coder/websocket` | `gorilla/websocket` | gorilla requires explicit write mutex; no context support; deprecated upstream — STATE.md locks coder/websocket |
| Per-message `c.Write()` | `c.Writer()` streaming | `Writer()` returns an `io.WriteCloser` for streaming a single message; `Write()` is simpler for discrete PTY chunks — prefer `Write()` |

**No new dependencies needed.** Everything required is already in go.mod or stdlib.

## Architecture Patterns

### Recommended Project Structure
```
internal/
├── pty/
│   ├── streamer.go      # Per-session PTY reader goroutine + fan-out to subscribers
│   └── subscriber.go    # Subscriber type with buffered channel + slow detection
│
├── handler/
│   ├── stream.go        # WebSocket upgrade handler, read loop, write loop
│   └── deps.go          # (existing) Add StreamAttacher interface
│
└── session/
    └── tmux.go          # (existing) Add SendKeys, ResizePane, GetPaneTTY methods
```

### Pattern 1: Per-Session Streamer with Fan-Out
**What:** A single goroutine per session reads from `/dev/pts/N` in a loop. It broadcasts each chunk to all subscriber channels non-blocking. If a subscriber's channel is full, it is evicted.

**When to use:** This is THE pattern for Phase 3 — one PTY reader, N WebSocket consumers.

**Example:**
```go
// Source: coder/websocket chat example pattern, adapted for binary PTY
type Streamer struct {
    mu          sync.RWMutex
    subscribers map[string]*Subscriber
    cancel      context.CancelFunc
}

type Subscriber struct {
    msgs      chan []byte
    closeSlow func()
}

func (s *Streamer) Broadcast(data []byte) {
    s.mu.RLock()
    defer s.mu.RUnlock()
    for _, sub := range s.subscribers {
        select {
        case sub.msgs <- data:
        default:
            go sub.closeSlow()
        }
    }
}
```

### Pattern 2: WebSocket Upgrade with Dual Read/Write Loops
**What:** The HTTP handler upgrades to WebSocket with `websocket.Accept()`, then spawns two goroutines: a write loop (drains subscriber channel → `c.Write(ctx, MessageBinary, data)`) and a read loop (reads client messages → dispatches input/resize). The handler blocks until both complete.

**When to use:** Every WebSocket connection in this system.

**Example:**
```go
// Source: coder/websocket pkg.go.dev API docs (verified)
func handleStream(w http.ResponseWriter, r *http.Request) {
    c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
        InsecureSkipVerify: true, // Tailscale handles auth
    })
    if err != nil { return }
    defer c.CloseNow()

    // CRITICAL: Do NOT use r.Context() after Accept — it may be cancelled
    // by the HTTP server. Use a fresh context bounded by connection lifetime.
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    // Set read limit high for PTY interaction
    c.SetReadLimit(65536)

    // Subscribe to PTY output
    sub := streamer.Subscribe(connID)
    defer streamer.Unsubscribe(connID)

    // Write loop: PTY output → WebSocket binary frames
    go func() {
        defer cancel()
        for {
            select {
            case data := <-sub.msgs:
                err := c.Write(ctx, websocket.MessageBinary, data)
                if err != nil { return }
            case <-ctx.Done():
                return
            }
        }
    }()

    // Read loop: client JSON messages → dispatch
    for {
        typ, data, err := c.Read(ctx)
        if err != nil { break }
        if typ == websocket.MessageText {
            handleControlMessage(ctx, data) // input or resize
        }
    }
}
```

### Pattern 3: PTY Device Reader Goroutine
**What:** Opens `/dev/pts/N` with `os.Open()` (read-only), reads in a loop with a 4-8KB buffer, broadcasts each chunk.

**When to use:** When a session starts or when the first client attaches.

**Example:**
```go
func (s *Streamer) readPTY(ctx context.Context, ptsPath string) {
    f, err := os.Open(ptsPath) // O_RDONLY
    if err != nil {
        slog.Error("failed to open PTY", "path", ptsPath, "error", err)
        return
    }
    defer f.Close()

    buf := make([]byte, 4096)
    for {
        select {
        case <-ctx.Done():
            return
        default:
        }
        n, err := f.Read(buf)
        if n > 0 {
            // MUST copy — buf is reused
            data := make([]byte, n)
            copy(data, buf[:n])
            s.Broadcast(data)
        }
        if err != nil {
            slog.Info("PTY read ended", "path", ptsPath, "error", err)
            return
        }
    }
}
```

### Pattern 4: Input Forwarding via tmux send-keys
**What:** Client sends `{"type":"input","data":"ls\n"}` as text frame. The handler calls `tmux send-keys -l -t <session_id> -- <data>` to forward literal characters.

**Critical detail:** The `-l` flag sends keys as **literal characters** (no interpretation of key names like `Enter`, `C-a`). Raw terminal input like `\n`, `\t`, control characters work correctly. The `--` prevents tmux from interpreting data starting with `-` as flags.

**Example:**
```go
// Add to Executor
func (e *Executor) SendKeys(ctx context.Context, id string, keys string) error {
    _, err := e.run(ctx, "send-keys", "-l", "-t", id, "--", keys)
    return err
}
```

### Pattern 5: Resize via tmux resize-pane
**What:** Client sends `{"type":"resize","cols":120,"rows":40}` as text frame. The handler calls `tmux resize-pane -t <session_id> -x <cols> -y <rows>`.

**When to use:** On initial connect (send current viewport size) AND on resize events.

**Verified:** `resize-pane -x width -y height` accepts absolute dimensions (tmux 3.6a confirmed via `list-commands`). `stty size` inside the pane will reflect the new dimensions.

**Example:**
```go
// Add to Executor
func (e *Executor) ResizePane(ctx context.Context, id string, cols, rows int) error {
    _, err := e.run(ctx, "resize-pane", "-t", id,
        "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
    return err
}
```

### Pattern 6: Getting Pane TTY Path
**What:** Query tmux for the PTY device path of a session's pane using `display-message -p '#{pane_tty}'`.

**Already available:** `Executor.DisplayMessage(ctx, id, "#{pane_tty}")` exists in `internal/session/tmux.go:145`. Returns e.g. `/dev/pts/6`.

**Example:**
```go
func (e *Executor) GetPaneTTY(ctx context.Context, id string) (string, error) {
    return e.DisplayMessage(ctx, id, "#{pane_tty}")
}
```

### Anti-Patterns to Avoid
- **Using `r.Context()` after `websocket.Accept()`:** The HTTP request context may be cancelled by the server after hijacking. Always use a fresh `context.Background()` or `context.WithCancel(context.Background())` for the WebSocket connection lifetime. (Source: coder/websocket Accept docs: "Note that using the http.Request Context after Accept returns may lead to unexpected behavior (see http.Hijacker)")
- **Blocking fan-out:** Never call `c.Write()` directly in the PTY reader goroutine. A slow client blocks all other clients and the PTY reader. Always use buffered channels with non-blocking send.
- **Forgetting to copy `buf` before broadcast:** The PTY read buffer is reused each iteration. Broadcasting the slice without copying leads to data races. Always `copy(data, buf[:n])`.
- **Not reading from the connection:** coder/websocket requires continuous reading to handle control frames (ping/pong/close). If the write-only pattern is used, call `c.CloseRead(ctx)`. But since we need to read input/resize messages, we run a read loop instead.
- **`send-keys` without `-l` flag:** Without `-l`, tmux interprets arguments as key names (e.g., `Enter`, `C-a`). Raw terminal data must use `-l` for literal character mode.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| WebSocket upgrade | Custom HTTP hijack + frame encoding | `websocket.Accept(w, r, opts)` | Frame encoding, masking, close handshake, compression are all complex |
| Concurrent write safety | External `sync.Mutex` around writes | `coder/websocket` built-in write serialization | Library internally uses `writeFrameMu` mutex; concurrent `c.Write()` calls are safe |
| Fan-out with backpressure | Custom ring buffer or lock-free queue | Buffered `chan []byte` + non-blocking send + `closeSlow()` | Proven pattern from coder/websocket official chat example; simple and correct |
| PTY input forwarding | Opening PTY for writing from Go | `tmux send-keys -l` | tmux handles terminal discipline, signal groups, and encoding correctly |
| Terminal resize | Raw `ioctl` TIOCSWINSZ on PTY | `tmux resize-pane -x -y` | tmux propagates SIGWINCH to pane process correctly |
| JSON frame parsing | Manual byte-level parsing | `encoding/json.Unmarshal` or `wsjson.Read` | Control messages are small; JSON overhead is negligible |

**Key insight:** tmux is the terminal multiplexer — let it handle terminal discipline (input routing, window size signaling, process management). The gateway's job is byte transport between PTY and WebSocket.

## Common Pitfalls

### Pitfall 1: PTY Read Blocks Indefinitely After Session Exit
**What goes wrong:** `os.Open("/dev/pts/N")` followed by `f.Read()` blocks when there's no output. When the tmux session exits or the pane process dies, the read may hang forever or return unexpected errors depending on whether the PTY master is closed.
**Why it happens:** PTY devices are character devices; `Read()` blocks until data is available. When the master side closes, behavior depends on the kernel — it may return `EIO` or hang.
**How to avoid:** Use a context-driven cancellation pattern. Run the `Read()` in a goroutine and use `select` with `ctx.Done()`. When the session is killed or exits, cancel the context and close the file descriptor. Also monitor `#{pane_dead}` periodically or detect `io.EOF`/`EIO` from the read.
**Warning signs:** Goroutine leak in `go tool pprof`; PTY reader goroutine survives session deletion.

### Pitfall 2: Slow Client Blocks PTY Reader (Backpressure Deadlock)
**What goes wrong:** Broadcasting to all subscriber channels synchronously. One slow WebSocket client fills its channel, the broadcast blocks, the PTY reader stops reading, tmux pane output buffers fill up.
**Why it happens:** Using blocking channel send (`ch <- data`) instead of non-blocking send with `select/default`.
**How to avoid:** Always use non-blocking send: `select { case ch <- data: default: go sub.closeSlow() }`. Close slow clients aggressively — they can reconnect.
**Warning signs:** All WebSocket clients freeze simultaneously; `strace` shows gateway blocked on `write` to PTY pipe.

### Pitfall 3: Data Race on Read Buffer
**What goes wrong:** PTY reader reads into a `[]byte` buffer, then broadcasts the slice to subscribers. On the next read iteration, the buffer is overwritten while subscribers are still reading.
**Why it happens:** Go slices are references; sending `buf[:n]` shares the backing array.
**How to avoid:** Always copy: `data := make([]byte, n); copy(data, buf[:n])` before broadcasting. Or use `append([]byte(nil), buf[:n]...)` idiom.
**Warning signs:** Garbled terminal output; data corruption that varies with timing.

### Pitfall 4: Using r.Context() After WebSocket Accept
**What goes wrong:** The WebSocket connection dies unexpectedly shortly after upgrading.
**Why it happens:** `websocket.Accept()` hijacks the HTTP connection. After hijacking, the HTTP server may cancel `r.Context()` at any time. If the WebSocket read/write loops use `r.Context()`, they get cancelled.
**How to avoid:** Create a fresh context: `ctx, cancel := context.WithCancel(context.Background())`. Tie cancellation to connection close, not HTTP request lifecycle.
**Warning signs:** WebSocket connections close immediately or within seconds of upgrade with context cancellation errors.

### Pitfall 5: send-keys Without -l Misinterprets Input
**What goes wrong:** User types `C-a` as literal text but tmux interprets it as the prefix key. Or user input starting with `-` is interpreted as a flag.
**Why it happens:** `send-keys` without `-l` interprets arguments as tmux key names. Without `--`, input starting with `-` is treated as a flag.
**How to avoid:** Always use `send-keys -l -t <id> -- <data>`. The `-l` flag disables key name lookup; `--` ends flag parsing.
**Warning signs:** Certain keystrokes don't arrive in the session; tmux errors on input starting with dashes.

### Pitfall 6: Resize Race on Connect
**What goes wrong:** Client connects and starts receiving PTY output at the old terminal size (120x40 from session creation). The resize message arrives a frame or two later, causing a brief visual glitch.
**Why it happens:** WebSocket handshake completes before the client sends its viewport dimensions.
**How to avoid:** Client MUST send a resize message as its first frame after connecting. The server should process resize before subscribing to PTY output (or at least before forwarding the first chunk). Document this as protocol requirement.
**Warning signs:** Terminal rendering glitches on initial connect; output wraps at wrong column count.

### Pitfall 7: Goroutine Leak on WebSocket Close
**What goes wrong:** Write loop goroutine keeps running after the WebSocket connection closes.
**Why it happens:** The write loop is blocked on `<-sub.msgs` and never checks for connection closure.
**How to avoid:** Both the read loop and write loop should select on `<-ctx.Done()`. When either loop exits, cancel the shared context so the other exits too.
**Warning signs:** Growing goroutine count over time in `/debug/pprof/goroutine`.

## Code Examples

Verified patterns from official sources:

### WebSocket Accept and Binary Write (coder/websocket)
```go
// Source: pkg.go.dev/github.com/coder/websocket — Accept, Write, MessageType docs (verified)
import "github.com/coder/websocket"

// Server-side: accept connection
c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
    InsecureSkipVerify: true, // origin check not needed; Tailscale network
})
if err != nil {
    http.Error(w, err.Error(), http.StatusInternalServerError)
    return
}
defer c.CloseNow()
c.SetReadLimit(65536) // 64KB — larger than default 32KB for PTY data

// Write binary PTY data
err = c.Write(ctx, websocket.MessageBinary, ptyData)

// Write JSON text event
err = c.Write(ctx, websocket.MessageText, jsonBytes)

// Read client message (returns type + data)
typ, data, err := c.Read(ctx)
// typ == websocket.MessageText for JSON control messages
// typ == websocket.MessageBinary (not expected from client in this protocol)
```

### Subscriber Fan-Out Pattern (from coder/websocket chat example)
```go
// Source: github.com/coder/websocket/internal/examples/chat/chat.go (verified)
type subscriber struct {
    msgs      chan []byte
    closeSlow func()
}

// Non-blocking publish — drop slow subscribers
func publish(subscribers map[*subscriber]struct{}, msg []byte) {
    for s := range subscribers {
        select {
        case s.msgs <- msg:
        default:
            go s.closeSlow()
        }
    }
}

// closeSlow implementation
closeSlow: func() {
    mu.Lock()
    defer mu.Unlock()
    closed = true
    if c != nil {
        c.Close(websocket.StatusPolicyViolation,
            "connection too slow to keep up with messages")
    }
}
```

### CloseRead for Write-Only Connections
```go
// Source: pkg.go.dev/github.com/coder/websocket#Conn.CloseRead (verified)
// NOT used in our case — we need to read input/resize messages.
// Documented here for completeness: if a future subscriber is read-only
// (e.g., openclaw), use CloseRead instead of a read loop.
ctx = c.CloseRead(ctx)
```

### tmux Commands (verified on tmux 3.6a)
```bash
# Get pane TTY path
tmux -S /run/tmux-shared/opencode.sock display-message -t s-a1b2c3 -p '#{pane_tty}'
# Returns: /dev/pts/6

# Send literal keystrokes
tmux -S /run/tmux-shared/opencode.sock send-keys -l -t s-a1b2c3 -- "ls -la\n"

# Resize pane to absolute dimensions
tmux -S /run/tmux-shared/opencode.sock resize-pane -t s-a1b2c3 -x 120 -y 40

# Check if pane process is dead
tmux -S /run/tmux-shared/opencode.sock display-message -t s-a1b2c3 -p '#{pane_dead}'
# Returns: 0 (alive) or 1 (dead)
```

### WebSocket Control Message Protocol
```go
// Client → Server (text frames only)
// Input message:
{"type": "input", "data": "ls -la\n"}

// Resize message:
{"type": "resize", "cols": 120, "rows": 40}

// Server → Client
// Binary frames: raw PTY output bytes (ANSI sequences preserved)
// Text frames: JSON events (future Phase 4, but protocol supports it now)
```

### Permission Check in WebSocket Handler
```go
// Source: internal/auth/principals.go (existing code)
p, ok := auth.PrincipalFromCtx(r.Context())
if !ok {
    http.Error(w, "unauthorized", http.StatusUnauthorized)
    return
}
if !p.Can(auth.PermAttachSession) {
    http.Error(w, "forbidden", http.StatusForbidden)
    return
}
// For input: check p.Can(auth.PermSendInput) before forwarding keystrokes
// openclaw has PermAttachSession but NOT PermSendInput
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| `gorilla/websocket` with external mutex | `coder/websocket` with built-in concurrent write safety | 2024 (Coder took over maintenance) | No need for external write serialization; `c.Write()` is internally mutex-protected |
| `tmux pipe-pane` + named pipes | Direct `/dev/pts/N` reading | Project decision (STATE.md) | Simpler, lower latency, preserves all ANSI sequences |
| `tmux capture-pane` polling | Continuous PTY read stream | Project decision (STATE.md) | Live streaming vs. snapshot polling; no ANSI mangling |
| `gorilla/websocket` `WriteMessage`/`ReadMessage` | `coder/websocket` `Write(ctx, typ, p)`/`Read(ctx)` | API difference | First-class context support; read returns `(MessageType, []byte, error)` |

**coder/websocket concurrency model (verified from source):**
- `Write()` and `Writer()` acquire `msgWriter.mu` (a channel-based mutex) before writing
- `writeFrame()` acquires `writeFrameMu` for the actual frame write
- Multiple goroutines can call `c.Write()` concurrently — they will serialize internally
- However, only one `Reader()`/`Read()` may be active at a time (documented in godoc)
- Despite built-in write safety, the fan-out pattern with per-subscriber channels is still preferred for backpressure control

## Open Questions

1. **PTY read behavior on session exit**
   - What we know: When the tmux pane process exits with `remain-on-exit on`, the pane stays visible but the master PTY may close. `Read()` on `/dev/pts/N` will likely return `EIO`.
   - What's unclear: Exact kernel behavior — does `Read()` return immediately with `EIO`, or does it hang? Does it differ between `remain-on-exit on` and a normal exit?
   - Recommendation: Handle both `EIO` and `io.EOF` as "session ended" signals. Add a 1-second select timeout on reads to detect cancellation. Test empirically during implementation.

2. **PTY read vs. tmux's internal buffering**
   - What we know: Reading from `/dev/pts/N` reads from the slave side of the PTY. tmux reads from the master side for its own screen buffer.
   - What's unclear: Whether opening the slave PTY device for reading in Go interferes with tmux's reading from the master side, or whether the slave side even delivers output (the slave is typically the writing side for the process, the master is the reading side for tmux).
   - Recommendation: **This is a critical technical risk.** The slave PTY (`/dev/pts/N`) is where the shell process *writes* output — tmux reads from the *master* side. A second reader on the slave side may not see the output at all, or may steal bytes from tmux. **Validate empirically before committing to this approach.** Fallback: use `tmux pipe-pane -o 'cat >&<fd>'` with a Unix pipe that the gateway reads. If direct PTY reading doesn't work, the `pipe-pane` fallback must be planned.

3. **Subscriber buffer size tuning**
   - What we know: The coder/websocket chat example uses buffer size 16 for text messages.
   - What's unclear: Optimal buffer size for binary PTY chunks (4KB each). Too small = frequent slow client eviction. Too large = memory per connection.
   - Recommendation: Start with 256 (256 × 4KB = 1MB max buffered per client). Tune based on testing.

## Sources

### Primary (HIGH confidence)
- `pkg.go.dev/github.com/coder/websocket` — Full API reference: Accept, Conn.Write, Conn.Read, MessageType constants, CloseRead, AcceptOptions (fetched and verified 2026-02-24)
- `github.com/coder/websocket` source code — `conn.go`, `write.go`, `read.go` (fetched from GitHub master branch, verified write serialization via `writeFrameMu` mutex)
- `github.com/coder/websocket/internal/examples/chat/chat.go` — Fan-out pattern with subscriber channels, `closeSlow()`, `CloseRead()` (fetched and verified 2026-02-24)
- `github.com/coder/websocket/internal/examples/echo/server.go` — Echo server pattern with Reader/Writer (fetched and verified 2026-02-24)
- tmux 3.6a man page — `send-keys -l`, `resize-pane -x -y`, `display-message -p '#{pane_tty}'`, `list-commands` output (verified on local system 2026-02-24)
- `/dev/pts/` device listing — verified gateway user (exe008) owns PTY devices with mode 0600 (local system 2026-02-24)

### Secondary (MEDIUM confidence)
- tmux `pipe-pane` as fallback — documented in man page; not the primary approach but available if direct PTY reading fails

### Tertiary (LOW confidence)
- Direct `/dev/pts/N` reading semantics — PTY master/slave split means reading from slave may not yield process output. **Requires empirical validation.** See Open Question #2.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — all libraries verified, already in go.mod, APIs confirmed from source
- Architecture: HIGH — fan-out pattern verified from official coder/websocket example; tmux commands verified on local system
- Pitfalls: HIGH — identified from source code analysis, documented API caveats, and known PTY behavior
- PTY read approach: MEDIUM — `/dev/pts/N` reading is the locked decision, but master/slave semantics need empirical validation; pipe-pane fallback available

**Research date:** 2026-02-24
**Valid until:** 2026-03-24 (stable domain; tmux 3.6a and coder/websocket v1.8.x are mature)
