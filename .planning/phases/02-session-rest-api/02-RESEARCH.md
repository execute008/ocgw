# Phase 2: Session REST API - Research

**Researched:** 2026-02-24
**Domain:** REST API session lifecycle with tmux backend
**Confidence:** HIGH

## Summary

Phase 2 delivers CRUD REST endpoints for opencode sessions backed by tmux. The gateway creates tmux sessions running `opencode` in a specified working directory, tracks them in an in-memory registry, and uses tmux introspection (`display-message`, `capture-pane`, `has-session`) to determine session status on each request. No new external dependencies are needed — the existing stack (Go 1.25.5, chi/v5, TOML config, auth middleware) provides everything required.

The key technical challenges are: (1) reliable opencode startup detection via `capture-pane` pattern matching, (2) correct session status detection for all four states (running/idle/needs_input/exited), and (3) session rediscovery on gateway restart from `tmux ls`. The tmux `remain-on-exit` option is essential — without it, tmux destroys sessions when the child process exits, making "exited" status undetectable.

**Primary recommendation:** Use `remain-on-exit on` for every session, `pane_dead` format variable for exited detection, and `capture-pane -p` text matching for idle/needs_input/running discrimination. Execute all tmux commands via `exec.Command("tmux", "-S", socketPath, ...)` with strict timeout contexts.

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions
- Server generates short prefixed IDs: `s-` + 6-char random hex (e.g. `s-a1b2c3`)
- Client can optionally provide a display name at creation time
- Display names are non-unique labels — the ID is always the real identifier
- tmux session is named after the server-generated ID (1:1 mapping, e.g. tmux session `s-a1b2c3`)
- Status is determined by inspecting tmux on each request (no background polling or caching)
- All four statuses implemented in Phase 2: running, idle, needs_input, exited — using tmux capture-pane to parse opencode output for prompt patterns
- `GET /sessions` returns a flat list with embedded details: `{"sessions": [{"id", "name", "status", "workdir", "created_at"}]}`
- `GET /sessions/{id}` returns the same object shape as a list item — no extra detail endpoint
- Working directory is validated (exists + accessible) before tmux session creation; return 400 on invalid path
- `POST /sessions` accepts only `workdir` (required) and `name` (optional) — no extra opencode args or env vars
- Response waits for opencode startup confirmation (short delay) before returning 201 — not fire-and-forget
- Configurable maximum concurrent sessions (set in config file); return 409 when at limit
- `DELETE /sessions/{id}` is idempotent — returns 200 OK even if session already exited
- Gateway maintains an in-memory session registry (ID, name, workdir, created_at); tmux is source of truth for liveness/status
- On gateway restart, sessions are rediscovered from `tmux ls` — registry is rebuilt from discovered sessions (metadata like name may be lost)
- Zombie prevention relies on `tmux kill-session` — tmux manages the process tree, no active PID tracking needed

### Claude's Discretion
- HTTP error response body format (error codes, messages)
- Exact opencode startup detection mechanism and timeout
- Internal session registry data structure
- How `tmux capture-pane` output is parsed for status detection patterns
- API versioning (or lack thereof) for Phase 2

### Deferred Ideas (OUT OF SCOPE)
None — discussion stayed within phase scope
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|-----------------|
| SESS-01 | User can create a new named opencode session with a specified working directory | `POST /sessions` → `tmux new-session -d -s {id} -c {workdir} -x 120 -y 40 'opencode'`; ID generation via `crypto/rand`; workdir validated with `os.Stat`; startup confirmed via `capture-pane` polling |
| SESS-02 | User can list all sessions with their current status (running / idle / needs_input / exited) | `GET /sessions` → iterate registry, for each: `display-message -p '#{pane_dead}'` + `capture-pane -p` text matching; return JSON array |
| SESS-03 | User can attach to an existing session (REST attach endpoint only in Phase 2) | `GET /sessions/{id}` returns session metadata; actual PTY attach deferred to Phase 3 WebSocket |
| SESS-04 | User can stop (kill) a running session | `DELETE /sessions/{id}` → `tmux kill-session -t {id}`; remove from registry; idempotent (200 even if already dead) |
| SESS-05 | Sessions continue running in tmux when no client is connected | `remain-on-exit on` + tmux persistence by design; no client connection needed for process to continue |
</phase_requirements>

## Standard Stack

### Core
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| Go stdlib `os/exec` | 1.25.5 | Execute tmux commands | No wrapper needed; `exec.CommandContext` provides timeout control |
| Go stdlib `crypto/rand` | 1.25.5 | Generate session IDs | Cryptographically secure random; `Read` + `hex.EncodeToString` |
| Go stdlib `encoding/json` | 1.25.5 | JSON request/response serialization | Standard for REST APIs in Go |
| Go stdlib `sync` | 1.25.5 | `sync.RWMutex` for in-memory session registry | Concurrent read access for list, exclusive write for create/delete |
| `github.com/go-chi/chi/v5` | v5.2.5 | HTTP routing with URL params and middleware | Already in use from Phase 1; `chi.URLParam(r, "id")` for path params |
| `tmux` (system binary) | 3.6a | Session backend — create, inspect, kill sessions | Already validated in Phase 1; all commands use `-S /run/tmux-shared/opencode.sock` |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| Go stdlib `strings` | 1.25.5 | Parse tmux output, capture-pane text matching | Status detection from capture-pane output |
| Go stdlib `time` | 1.25.5 | Timeouts for tmux commands, startup polling | `context.WithTimeout` for exec commands, polling loops |
| Go stdlib `os` | 1.25.5 | `os.Stat` for workdir validation | Validate working directory exists before session creation |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| `os/exec` for tmux | Go tmux client library | No mature Go tmux library exists; `os/exec` is reliable and well-understood |
| `sync.RWMutex` for registry | `sync.Map` | `sync.Map` optimized for append-mostly; RWMutex is clearer for registry CRUD pattern |
| `crypto/rand` for IDs | `uuid` package | UUIDs are overkill; `s-` + 6 hex chars = 16M possibilities, sufficient for local gateway |

**Installation:** No new dependencies needed. All tools are Go stdlib or already in `go.mod`.

## Architecture Patterns

### Recommended Project Structure
```
internal/
├── session/
│   ├── registry.go      # In-memory session registry (sync.RWMutex + map)
│   ├── session.go        # Session type, ID generation
│   ├── tmux.go           # All tmux command execution (create, kill, inspect, capture)
│   └── status.go         # Status detection logic (pane_dead, capture-pane parsing)
├── handler/
│   └── session.go        # HTTP handlers: Create, List, Get, Delete
├── auth/                  # (existing from Phase 1)
│   ├── principals.go
│   ├── middleware.go
│   └── require.go
└── config/
    └── config.go          # (existing — add MaxSessions field)
```

### Pattern 1: Session Registry with RWMutex
**What:** Thread-safe in-memory map keyed by session ID, protected by `sync.RWMutex`. Registry stores metadata (ID, name, workdir, created_at). Status is NOT cached — always queried from tmux on demand.
**When to use:** All session CRUD operations.
**Example:**
```go
type Registry struct {
    mu       sync.RWMutex
    sessions map[string]*Session  // keyed by session ID (e.g. "s-a1b2c3")
}

type Session struct {
    ID        string    `json:"id"`
    Name      string    `json:"name"`
    Workdir   string    `json:"workdir"`
    CreatedAt time.Time `json:"created_at"`
}

func (r *Registry) Add(s *Session) {
    r.mu.Lock()
    defer r.mu.Unlock()
    r.sessions[s.ID] = s
}

func (r *Registry) Get(id string) (*Session, bool) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    s, ok := r.sessions[id]
    return s, ok
}

func (r *Registry) Count() int {
    r.mu.RLock()
    defer r.mu.RUnlock()
    return len(r.sessions)
}
```

### Pattern 2: tmux Command Executor
**What:** Centralized function to run tmux commands with context timeout and the shared socket path. All tmux invocations go through this to avoid forgetting `-S`.
**When to use:** Every tmux interaction.
**Example:**
```go
const socketPath = "/run/tmux-shared/opencode.sock"

func tmuxCmd(ctx context.Context, args ...string) (string, error) {
    fullArgs := append([]string{"-S", socketPath}, args...)
    cmd := exec.CommandContext(ctx, "tmux", fullArgs...)
    out, err := cmd.CombinedOutput()
    return strings.TrimSpace(string(out)), err
}
```

### Pattern 3: Status Detection Pipeline
**What:** Two-phase status check: first query `pane_dead` via `display-message`, then if alive, `capture-pane` for text pattern matching.
**When to use:** `GET /sessions` and `GET /sessions/{id}`.
**Example:**
```go
func detectStatus(ctx context.Context, sessionID string) (string, error) {
    // Phase 1: Check if session exists and if pane process exited
    out, err := tmuxCmd(ctx, "display-message", "-t", sessionID, "-p", "#{pane_dead}")
    if err != nil {
        // Session doesn't exist in tmux at all
        return "exited", nil
    }
    if strings.TrimSpace(out) == "1" {
        return "exited", nil
    }

    // Phase 2: Capture pane output for pattern matching
    paneOut, err := tmuxCmd(ctx, "capture-pane", "-t", sessionID, "-p")
    if err != nil {
        return "running", nil  // fallback if capture fails
    }

    // Check for opencode prompt patterns
    if strings.Contains(paneOut, "Ask anything") {
        return "idle", nil
    }
    // needs_input patterns would indicate opencode is waiting for user decision
    // (specific patterns TBD based on opencode behavior)
    if containsNeedsInputPattern(paneOut) {
        return "needs_input", nil
    }

    return "running", nil
}
```

### Pattern 4: Session Creation with Startup Confirmation
**What:** Create tmux session, then poll `capture-pane` output for opencode startup indicator before returning 201.
**When to use:** `POST /sessions`.
**Example:**
```go
func createSession(ctx context.Context, id, workdir string) error {
    // Set remain-on-exit BEFORE starting (via session option or environment)
    _, err := tmuxCmd(ctx, "new-session", "-d", "-s", id, "-c", workdir,
        "-x", "120", "-y", "40", "opencode")
    if err != nil {
        return fmt.Errorf("tmux new-session: %w", err)
    }
    // Set remain-on-exit so exited sessions remain detectable
    tmuxCmd(ctx, "set-option", "-t", id, "remain-on-exit", "on")

    // Poll for startup (opencode renders its TUI including "Ask anything...")
    deadline := time.After(10 * time.Second)
    ticker := time.NewTicker(500 * time.Millisecond)
    defer ticker.Stop()
    for {
        select {
        case <-deadline:
            return fmt.Errorf("opencode startup timeout")
        case <-ticker.C:
            out, _ := tmuxCmd(ctx, "capture-pane", "-t", id, "-p")
            if strings.Contains(out, "Ask anything") {
                return nil  // startup confirmed
            }
        }
    }
}
```

### Pattern 5: Handler Structure with Auth
**What:** HTTP handlers that extract Principal from context, parse request bodies, call session service, return JSON.
**When to use:** All REST endpoints.
**Example:**
```go
func (h *SessionHandler) Create(w http.ResponseWriter, r *http.Request) {
    // Principal already validated by RequireAuth + RequirePermission middleware
    var req struct {
        Workdir string `json:"workdir"`
        Name    string `json:"name"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        writeError(w, http.StatusBadRequest, "invalid request body")
        return
    }
    if req.Workdir == "" {
        writeError(w, http.StatusBadRequest, "workdir is required")
        return
    }
    // Validate workdir exists
    info, err := os.Stat(req.Workdir)
    if err != nil || !info.IsDir() {
        writeError(w, http.StatusBadRequest, "workdir does not exist or is not a directory")
        return
    }
    // Check max sessions limit
    if h.registry.Count() >= h.maxSessions {
        writeError(w, http.StatusConflict, "maximum concurrent sessions reached")
        return
    }
    // ... create session, return 201
}
```

### Pattern 6: Gateway Startup — Socket chmod + Session Rediscovery
**What:** On startup, the gateway must: (1) ensure the tmux socket has correct permissions (chmod 660), and (2) rebuild the in-memory registry from `tmux ls`.
**When to use:** `main()` initialization, before starting HTTP server.
**Example:**
```go
func ensureSocketPermissions(socketPath string) error {
    return os.Chmod(socketPath, 0660)
}

func rediscoverSessions(ctx context.Context, registry *Registry) error {
    out, err := tmuxCmd(ctx, "list-sessions", "-F", "#{session_name}:#{session_created}")
    if err != nil {
        // No sessions or tmux not running — not fatal
        return nil
    }
    for _, line := range strings.Split(out, "\n") {
        parts := strings.SplitN(line, ":", 2)
        if len(parts) < 1 || !strings.HasPrefix(parts[0], "s-") {
            continue  // skip non-gateway sessions (e.g. "init")
        }
        sess := &Session{
            ID:   parts[0],
            Name: parts[0],  // name metadata lost on restart
        }
        // Parse created timestamp if available
        registry.Add(sess)
    }
    return nil
}
```

### Anti-Patterns to Avoid
- **Caching tmux status:** Decision says "determined on each request" — never cache status between requests
- **Using `-L` instead of `-S`:** All tmux commands MUST use `-S /run/tmux-shared/opencode.sock` (Phase 1 finding)
- **Forgetting `remain-on-exit`:** Without it, tmux destroys the session when opencode exits, making "exited" status undetectable
- **Bare `exec.Command` without timeout:** Always use `exec.CommandContext` with a reasonable timeout (5s for inspections, 10s for create)
- **Storing status in registry:** Status MUST come from tmux each time — the registry only stores immutable metadata
- **`json.Unmarshal` from `ioutil.ReadAll`:** Use `json.NewDecoder(r.Body).Decode` for streaming request parsing

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Random ID generation | Custom RNG | `crypto/rand.Read` + `hex.EncodeToString` | Cryptographic quality; 3 bytes → 6 hex chars |
| JSON error responses | Ad-hoc `fmt.Fprintf` | Consistent `writeError(w, status, msg)` helper | Uniform error format across all endpoints |
| Concurrent map access | Bare `map` with separate lock management | `sync.RWMutex`-wrapped `Registry` type | Encapsulates locking; prevents forgetting lock/unlock |
| tmux socket path | Hardcoded string in each handler | Single `tmuxCmd()` function with socket path from config | Phase 1 lesson: socket path must come from config, never hardcoded |
| Workdir validation | Manual path traversal checks | `os.Stat` + `filepath.Abs` | OS-level validation handles symlinks, permissions correctly |

**Key insight:** The only "new" logic in this phase is the tmux command orchestration and capture-pane pattern matching. Everything else (routing, auth, config, JSON) is standard Go HTTP patterns already established in Phase 1.

## Common Pitfalls

### Pitfall 1: tmux Session Disappears After Process Exit
**What goes wrong:** opencode exits (crash or normal), tmux destroys the entire session, `GET /sessions` shows "exited" as the session simply vanishing from registry.
**Why it happens:** tmux default behavior is to close the pane and session when the child process exits.
**How to avoid:** Set `remain-on-exit on` for every gateway-managed session immediately after creation: `tmux set-option -t {id} remain-on-exit on`. Verified experimentally: with this option, `pane_dead=1` and `pane_dead_status` shows exit code.
**Warning signs:** Sessions disappearing from `tmux ls` without going through DELETE.

### Pitfall 2: tmux Socket Permissions Reset on Server Restart
**What goes wrong:** tmux server restarts (crash, OOM, manual restart), socket resets to 0600, openclaw gets "access not allowed".
**Why it happens:** tmux 3.6a always creates sockets as 0600 (no `socket-mode` option exists).
**How to avoid:** Gateway startup must `chmod 660 /run/tmux-shared/opencode.sock`. Also consider running chmod after any tmux command that might restart the server.
**Warning signs:** openclaw requests failing with tmux permission errors.

### Pitfall 3: Race Between Create and Max Sessions Check
**What goes wrong:** Two concurrent `POST /sessions` requests both see `count < max` and both proceed, exceeding the limit.
**Why it happens:** Check-then-act without holding the lock across the entire create operation.
**How to avoid:** Hold the write lock from count check through registry insertion: `Lock() → check count → create tmux session → add to registry → Unlock()`. Do NOT use RLock for the count check inside the create flow.
**Warning signs:** Session count exceeding configured maximum.

### Pitfall 4: `exec.Command` Hanging on Dead tmux Server
**What goes wrong:** tmux server is dead, `exec.Command("tmux", ...)` hangs indefinitely waiting for response.
**Why it happens:** tmux client connects to the socket and may block if the server is in a bad state.
**How to avoid:** Always use `exec.CommandContext(ctx, ...)` with a timeout context (5 seconds for queries, 10 seconds for create operations).
**Warning signs:** Handler latency spikes, goroutine count climbing.

### Pitfall 5: Stale Registry Entries After Manual `tmux kill-session`
**What goes wrong:** Someone manually kills a tmux session; the in-memory registry still thinks it exists.
**Why it happens:** Registry has no background sync; it relies on tmux as source of truth only when status is queried.
**How to avoid:** On status detection, if `tmux display-message -t {id}` fails (session not found), treat as "exited" and optionally remove from registry. The `GET /sessions` flow must handle this gracefully.
**Warning signs:** GET returning sessions that no longer exist in tmux.

### Pitfall 6: opencode Startup Detection False Positives
**What goes wrong:** `capture-pane` matches "Ask anything" in scrollback from a previous state, not the current screen.
**Why it happens:** `capture-pane -p` returns visible pane content; if opencode redraws, old content might linger in buffer.
**How to avoid:** For startup detection, use `-S 0` (start from beginning of visible area) and check multiple lines for the full TUI signature (banner + prompt). The polling loop should have a reasonable timeout (10s).
**Warning signs:** `POST /sessions` returning 201 before opencode is actually ready.

### Pitfall 7: Session ID Collision
**What goes wrong:** Two sessions get the same random hex ID.
**Why it happens:** 3 bytes = 16M possibilities; improbable but possible with many sessions over time.
**How to avoid:** After generating an ID, check if it already exists in the registry. Retry if collision detected (up to 3 attempts).
**Warning signs:** `tmux new-session` failing with "duplicate session" error.

## Code Examples

Verified patterns from official sources and local testing:

### Session ID Generation
```go
// Source: Go stdlib crypto/rand + encoding/hex
import (
    "crypto/rand"
    "encoding/hex"
    "fmt"
)

func generateSessionID() (string, error) {
    b := make([]byte, 3) // 3 bytes = 6 hex chars
    if _, err := rand.Read(b); err != nil {
        return "", fmt.Errorf("generating session ID: %w", err)
    }
    return "s-" + hex.EncodeToString(b), nil
}
```

### tmux Session Creation (Verified on tmux 3.6a)
```bash
# Create session with working directory and fixed terminal size
tmux -S /run/tmux-shared/opencode.sock new-session -d -s s-a1b2c3 -c /home/user/project -x 120 -y 40 'opencode'

# Enable remain-on-exit to detect process exit
tmux -S /run/tmux-shared/opencode.sock set-option -t s-a1b2c3 remain-on-exit on

# Verify session exists
tmux -S /run/tmux-shared/opencode.sock has-session -t s-a1b2c3
# Returns exit code 0 if exists, 1 if not

# Check if pane process is alive (pane_dead: 0=alive, 1=exited)
tmux -S /run/tmux-shared/opencode.sock display-message -t s-a1b2c3 -p '#{pane_dead}:#{pane_dead_status}'
# Output: "0:" (alive) or "1:0" (exited with code 0)

# Capture pane content for status detection
tmux -S /run/tmux-shared/opencode.sock capture-pane -t s-a1b2c3 -p

# List all sessions with metadata
tmux -S /run/tmux-shared/opencode.sock list-sessions -F '#{session_name}:#{session_created}'

# Kill session (idempotent — fails silently if already dead when using error handling)
tmux -S /run/tmux-shared/opencode.sock kill-session -t s-a1b2c3
```

### opencode Startup Detection (Verified Experimentally)
```
# Opencode 1.2.10 TUI renders within ~3-5 seconds. After startup, capture-pane shows:
#   - ASCII art banner ("OPENCODE" in block letters)
#   - Input prompt: "Ask anything..." with varying placeholder text
#   - Bottom status bar: working directory (left) + version "1.2.10" (right)
#
# Detection string (verified): "Ask anything"
# This appears only when opencode is idle and ready for input.
# During active processing, the prompt area shows progress/output instead.
```

### chi Router Wiring with Auth
```go
// Source: Phase 1 established pattern (cmd/gateway/main.go)
r.Group(func(r chi.Router) {
    r.Use(auth.RequireAuth(cfg.HumanJWTSecret, cfg.OpenclawToken))

    // Session routes — both principals can create/list
    r.With(auth.RequirePermission(auth.PermCreateSession)).Post("/sessions", h.Create)
    r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions", h.List)
    r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions/{id}", h.Get)

    // Only human can stop sessions (PermStopSession)
    r.With(auth.RequirePermission(auth.PermStopSession)).Delete("/sessions/{id}", h.Delete)
})
```

### JSON Response Helpers
```go
func writeJSON(w http.ResponseWriter, status int, data any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
    writeJSON(w, status, map[string]string{"error": message})
}
```

### Config Extension for MaxSessions
```go
// Add to internal/config/config.go Config struct:
type Config struct {
    ListenPort     int    `toml:"listen_port"`
    SocketPath     string `toml:"tmux_socket_path"`
    HumanJWTSecret string `toml:"human_jwt_secret"`
    OpenclawToken  string `toml:"openclaw_token"`
    MaxSessions    int    `toml:"max_sessions"`
}

// In LoadFile, add default:
if cfg.MaxSessions == 0 {
    cfg.MaxSessions = 10 // sensible default
}
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| `tmux -L` for named sockets | `tmux -S` for shared sockets | Phase 1 discovery | Cross-user access requires `-S`; all code must use it |
| Trust socket permissions | chmod 660 after every server start | Phase 1 discovery | tmux 3.6a resets to 0600; gateway startup must re-chmod |
| `os/exec.Command` | `os/exec.CommandContext` | Go 1.7+ | Context-based timeout is standard; bare Command is a bug |
| `ioutil.ReadAll` + `json.Unmarshal` | `json.NewDecoder(r.Body).Decode` | Go 1.16+ deprecated ioutil | Streaming decode, no buffer copy |

**Deprecated/outdated:**
- `ioutil` package: deprecated since Go 1.16; use `io` and `os` directly
- `encoding/json/v2`: experimental in Go 1.25; stick with standard `encoding/json` for stability

## Open Questions

1. **opencode "needs_input" pattern**
   - What we know: opencode 1.2.10 TUI shows "Ask anything..." when idle. During processing, it shows progress.
   - What's unclear: What exact text pattern appears when opencode explicitly needs user input (e.g., permission prompts, clarification requests). The "needs_input" status needs a capture-pane text pattern to match against.
   - Recommendation: During implementation, run opencode in a tmux session, trigger a permission prompt or clarification request, and capture the pane output to identify the pattern. Start with a broad pattern (anything that's not "Ask anything" and not clearly running = running), then refine. Phase 4 (events) may refine this further with structured event parsing.

2. **opencode crash behavior**
   - What we know: `remain-on-exit on` keeps the pane visible with `pane_dead=1` and the exit code.
   - What's unclear: If opencode segfaults or is OOM-killed, does `pane_dead_status` reflect the signal number or just exit code?
   - Recommendation: Test with `kill -9` on the opencode PID inside a remain-on-exit session. Regardless of the exact status value, `pane_dead=1` is sufficient to report "exited".

3. **Rediscovery metadata loss**
   - What we know: On gateway restart, `tmux ls` gives session names and created timestamps. Display name metadata is lost.
   - What's unclear: Whether workdir can be recovered from the tmux session (e.g., via `display-message -p '#{pane_current_path}'`).
   - Recommendation: Test `#{pane_current_path}` and `#{session_path}` format variables. If workdir is recoverable, populate it during rediscovery. If not, store it as empty and document the limitation.

## Sources

### Primary (HIGH confidence)
- Local tmux 3.6a testing — all tmux commands verified on the actual system
- Local opencode 1.2.10 testing — TUI output captured via `capture-pane -p`, startup patterns confirmed
- Phase 1 summaries (01-01, 01-02, 01-03) — socket lifecycle, daemon skeleton, auth middleware patterns
- Go stdlib documentation — `os/exec`, `crypto/rand`, `encoding/json`, `sync` packages

### Secondary (MEDIUM confidence)
- Go chi/v5 `URLParam` — verified via `go doc` on local module cache
- `pane_dead` / `pane_dead_status` / `remain-on-exit` — verified experimentally on tmux 3.6a

### Tertiary (LOW confidence)
- opencode "needs_input" detection pattern — only idle state ("Ask anything") verified; other states need investigation during implementation

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — all Go stdlib and existing dependencies, no new packages
- Architecture: HIGH — patterns derived from Phase 1 established code and tmux 3.6a verification
- Pitfalls: HIGH — socket permissions, remain-on-exit, and timing issues all verified experimentally
- Status detection: MEDIUM — idle pattern verified, needs_input pattern needs runtime investigation

**Research date:** 2026-02-24
**Valid until:** 2026-03-24 (stable domain — tmux 3.6a and Go stdlib won't change)
