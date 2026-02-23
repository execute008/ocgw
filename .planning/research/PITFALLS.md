# Pitfalls Research

**Domain:** Go tmux gateway / remote terminal session manager with cross-user Linux access, PTY-over-WebSocket streaming, FCM push notifications, and Flutter mobile client
**Researched:** 2026-02-23
**Confidence:** HIGH (Linux permissions: official man pages; gorilla/websocket concurrency: official pkg.go.dev docs; tmux socket/server-access: official man pages; FCM: official Firebase docs; xterm.dart: official repo; creack/pty: official repo)

---

## Critical Pitfalls

### Pitfall 1: tmux Socket Directory Owned by UID — Cross-User Access Silently Fails

**What goes wrong:**
By default, tmux stores its server socket in a directory named `tmux-<UID>` under `TMUX_TMPDIR` or `/tmp`. The directory is created by tmux and **must not be world-readable, writable, or executable** (per tmux man page). This means even if you chmod the socket file to group-writable, a second user cannot reach it because the socket's parent directory denies access. The cross-user openclaw client gets `ENOENT` or `EACCES` at the directory level, not the socket level.

**Why it happens:**
Teams focus on the socket file permissions (`chmod 660 socket`) while ignoring the directory permissions. Linux socket access requires both the directory and the file to be traversable (execute bit) and writable by the connecting user. The tmux man page explicitly notes the `tmux-UID` directory must not be world-accessible, and tmux enforces this itself on startup.

**How to avoid:**
Use `tmux -S /path/to/shared/socket` (the `-S` flag provides a **full path**, bypassing the `tmux-UID` directory entirely). Place the socket in a directory owned by a shared group (`tmux-shared` group, mode `2775`), and set the socket file mode to `0660` after server start. Configure via `tmux_socket_path` in a startup script that runs `chmod g+w <socket>` immediately after `tmux start-server`. Verify with `stat` on both the directory and socket file.

**Warning signs:**
- openclaw container gets connection errors to tmux but gateway user succeeds
- `ls -la /tmp/tmux-<UID>/` shows `drwx------` on the directory
- `tmux -S /path/socket attach` works from owner but not from second user even with socket perms set

**Phase to address:** Phase 1 (Foundation / tmux server setup) — must be validated before building any gateway logic

---

### Pitfall 2: gorilla/websocket Concurrent Write Panic — Silent Data Corruption or Runtime Crash

**What goes wrong:**
gorilla/websocket explicitly documents: *"Applications are responsible for ensuring that no more than one goroutine calls the write methods concurrently."* When streaming PTY output, developers typically run a goroutine reading from the PTY file descriptor and writing to the WebSocket, while a separate goroutine handles control frames (ping/close), or sends structured JSON events on the same connection. Two concurrent writes cause undefined behavior — typically a panic: `concurrent write to websocket connection`.

**Why it happens:**
PTY streaming is naturally a continuous goroutine loop (`io.Copy`-style). Structured event delivery (session status, FCM triggers) arrives asynchronously. It's intuitive to write them directly to the same WebSocket connection from different goroutines without considering write serialization.

**How to avoid:**
Use a single dedicated writer goroutine per WebSocket connection with a channel-based write queue. All writes — PTY data, structured events, pings — go through a `chan []byte` or `chan WebSocketMessage`, and one goroutine drains that channel and writes to the connection. Never call `WriteMessage` or `WriteJSON` from more than one goroutine. Use `WriteControl` only for close/ping (it is documented as safe to call concurrently with other methods, but not WriteMessage).

**Warning signs:**
- Intermittent panics in production but not in testing (low concurrency in tests masks the race)
- `go test -race` reports write-to-map or concurrent write in websocket internals
- Connection drops only when both PTY data and a status event arrive simultaneously

**Phase to address:** Phase 2 (PTY streaming over WebSocket) — build with the channel-writer pattern from the start; retrofit is painful

---

### Pitfall 3: PTY Window Size Not Propagated — TUI Applications Break Visually

**What goes wrong:**
When a client connects and starts streaming a tmux session, the PTY's terminal size (`TIOCSWINSZ` ioctl) is never set to match the client's viewport. TUI applications (htop, vim, opencode's UI) query terminal dimensions and render to that size. If the PTY is stuck at 80×24 (default), output is wrapped, truncated, or garbage-rendered in the Flutter client's actual viewport.

Additionally, when a client resizes (phone rotation, keyboard appears/disappears), the gateway must propagate a resize event back to tmux via `tmux resize-window` or `TIOCSWINSZ` on the pty master fd, and then signal the child process via `SIGWINCH`. Omitting this causes progressive rendering corruption as the session continues.

**Why it happens:**
The creack/pty library provides `pty.Setsize(ptmx, &pty.Winsize{...})` and the example in their README shows `pty.InheritSize` for local use. For remote sessions, no automatic mechanism exists — the developer must explicitly handle client-reported dimensions and propagate them. It's easy to ship the "happy path" without resize support.

**How to avoid:**
Define a resize message type in the WebSocket protocol (e.g., `{"type":"resize","cols":120,"rows":40}`). On receipt, call `tmux resize-window -t <session> -x <cols> -y <rows>` (which resizes the tmux window and sends SIGWINCH to the process). Also call `pty.Setsize` on the pty master fd if the gateway holds it. For the Flutter client, listen to `TerminalView` size changes and send resize messages.

**Warning signs:**
- `vim` or `htop` renders correctly in a local terminal but appears truncated/overlapping in the Flutter app
- Text wraps mid-word at column 80 regardless of Flutter viewport width
- `stty size` inside the tmux pane returns `24 80` even when the client viewport is larger

**Phase to address:** Phase 2 (PTY streaming) — handle resize from day one; it's a core protocol concern, not a polish item

---

### Pitfall 4: tmux `pipe-pane` / `capture-pane` vs Raw PTY Streaming — Wrong Tool for the Job

**What goes wrong:**
When implementing PTY streaming, developers reach for `tmux pipe-pane` or `tmux capture-pane` because they look like "the tmux way" to get output. `capture-pane` is designed for snapshot screenshots of the current pane content (rendered terminal state, not raw byte stream). `pipe-pane` pipes pane output to an external command but adds tmux framing and is not suitable for bidirectional interactive streaming. Both approaches fail for interactive terminal use (cursor positioning, ANSI control sequences are mangled or lost).

**Why it happens:**
tmux commands are well-documented and appear simpler than opening the PTY file descriptor directly. Developers unfamiliar with PTY internals default to the "tmux API" rather than using the pty file descriptor.

**How to avoid:**
For interactive streaming, open the PTY master file descriptor directly (the underlying `/dev/pts/N` device that tmux is using for the pane) or use tmux's **control mode** (`tmux -C`) which provides a machine-readable protocol. Control mode is the correct approach for gateway integration: it emits structured output events and accepts commands programmatically. Alternatively, read from the PTY master fd via `/proc/<tmux-pid>/fd/` if control mode is too complex for v1.

**Warning signs:**
- ANSI escape sequences appear as literal text in the Flutter terminal widget
- `vim` or `less` renders as static text, not interactive
- Backspace/arrow keys don't work

**Phase to address:** Phase 1/2 design decision — establish the streaming mechanism before implementing the WebSocket layer

---

### Pitfall 5: Go Daemon Not Reaping Zombie Child Processes — Memory/PID Table Leak

**What goes wrong:**
When the Go daemon spawns tmux (or opencode processes) and those processes exit, if the parent doesn't call `Wait()` on them, they become zombies — entries in the process table that consume a PID slot until reaped. Under continuous session creation/destruction, the PID table fills up, causing `fork: resource temporarily unavailable` errors.

**Why it happens:**
Go's `os/exec.Cmd.Start()` requires `cmd.Wait()` to clean up the child. If the process exits while the daemon is busy, or if the daemon crashes and restarts, zombies accumulate. Go does not automatically reap children like a proper init process (PID 1) does.

**How to avoid:**
Always call `cmd.Wait()` in a goroutine after `cmd.Start()`, regardless of whether you care about the exit status. Use a `context.Context` to cancel child processes cleanly. For tmux specifically, since the gateway is managing the tmux **server** (not individual panes), track the server process and reap it on shutdown. Implement a process registry that tracks all spawned processes and ensures Wait is called.

**Warning signs:**
- `ps aux | grep defunct` shows accumulating `<defunct>` (zombie) processes
- Session creation starts failing with "resource temporarily unavailable" after many create/destroy cycles
- System `ulimit -u` (max processes) approached or exceeded

**Phase to address:** Phase 1 (Gateway daemon foundation) — process lifecycle management must be correct from the first implementation

---

### Pitfall 6: FCM Token Expiry / App Kill Not Handled — Silent Notification Failures

**What goes wrong:**
FCM device tokens are not permanent. Tokens change when: the user reinstalls the app, clears app data, or FCM rotates the token. When the gateway sends a notification to a stale token, FCM returns an error (HTTP 404 `UNREGISTERED` or `NOT_FOUND`). Projects that don't handle this response continue storing the dead token and silently drop all subsequent notifications to that device.

Additionally, FCM has a v1 HTTP API (recommended, OAuth2-based) and the older legacy HTTP API (deprecated, API key-based). The legacy API is being sunset; projects using it will break.

**Why it happens:**
Token management is often deferred as a "polish" concern. Initial implementations store one token and never update it. FCM error responses are not checked or logged.

**How to avoid:**
Use the FCM HTTP v1 API with OAuth2 service account credentials (not the legacy API key). In the Flutter app, use `FirebaseMessaging.onTokenRefresh` to detect token changes and push the new token to the gateway via an authenticated API call. On the server side, parse FCM responses: if `UNREGISTERED` or `NOT_FOUND`, delete the token from storage. If `INVALID_ARGUMENT`, log and investigate. The `google.golang.org/api/fcm/v1` Go package or direct HTTP v1 API calls are both viable.

**Warning signs:**
- Notifications work in dev but stop after the app is reinstalled
- FCM responses contain error codes that are never logged
- Using `Authorization: key=<legacy_key>` header (legacy API) instead of `Authorization: Bearer <oauth2_token>`

**Phase to address:** Phase 3 (FCM push notifications) — implement token refresh handling before shipping; it's not optional

---

### Pitfall 7: Two-Principal Auth Tokens Not Scoped — openclaw Gets Human Permissions

**What goes wrong:**
When implementing two-principal auth (human token + openclaw service token), developers often implement a single token validation path and assign the same permission set to both principals. The openclaw service account can then perform human-only operations (e.g., creating sessions with arbitrary commands, stopping all sessions, accessing session input streams that should be human-only). This is a privilege escalation risk.

**Why it happens:**
It's simpler to implement a single `isAuthenticated` check. The access model for service accounts vs. human users is defined in requirements but not enforced in middleware.

**How to avoid:**
Implement a `Principal` type (not just a boolean) that carries the identity and permission set. Enforce scoping at the handler layer: `requirePrincipal(PrincipalTypeHuman)` on interactive input endpoints, `requirePrincipal(PrincipalTypeService)` or both on read/status endpoints. The service token should be long-lived and stored in an environment variable/config file; the human token can be shorter-lived. Never accept both tokens interchangeably for privileged operations.

**Warning signs:**
- A single `isValid(token)` function that returns `bool` without carrying principal type
- No middleware or handler-level assertions on principal type
- Tests that only verify "authenticated vs. unauthenticated," not "human vs. service"

**Phase to address:** Phase 2 (Auth) — must be designed with principal type from the beginning; adding scoping later requires retrofitting every handler

---

### Pitfall 8: Flutter Terminal Emulator Chokes on Multi-Byte / Incomplete UTF-8 Sequences

**What goes wrong:**
PTY output arrives as a raw byte stream. When a PTY write is split across two WebSocket frames (or two reads from the network buffer), a multi-byte UTF-8 character can be split between frames. The Flutter terminal widget (`xterm.dart`) receives the first partial byte sequence and either renders garbage (replacement character `U+FFFD`), throws an exception, or silently drops subsequent bytes, causing permanent rendering corruption for the rest of the connection.

Similarly, ANSI escape sequences (e.g., `\x1b[31m`) can arrive split across frames, causing the emulator's state machine to enter a broken state.

**Why it happens:**
WebSocket is a message-framed protocol, but PTY data is a raw byte stream. When the gateway reads from the PTY in chunks (`Read(buf)`), it produces chunks of arbitrary size that may split multi-byte sequences. Sending each `Read` result as one WebSocket frame is the obvious implementation, but it doesn't respect character boundaries.

**How to avoid:**
Either: (a) use binary WebSocket frames and accumulate bytes in the Flutter client into a `Uint8List` that is fed to the terminal emulator's `write(bytes)` method — `xterm.dart` handles buffering internally if you write raw bytes; or (b) ensure the gateway sends data in chunks that respect UTF-8 character boundaries (use `unicode/utf8.Valid` on the chunk; if not valid, split at the last valid character boundary and buffer the remainder). Option (a) is simpler and correct.

**Warning signs:**
- Random Unicode replacement characters (`?` or boxes) appearing in terminal output
- Terminal becomes unresponsive after displaying a file with emoji or CJK characters
- ANSI color sequences render as literal `[32m` text occasionally

**Phase to address:** Phase 2 (PTY streaming) and Phase 4 (Flutter terminal widget) — address protocol design in Phase 2, validate rendering in Phase 4

---

### Pitfall 9: Session Persistence Without Client — Stale Sessions Accumulate Silently

**What goes wrong:**
The design requires sessions to optionally persist when no clients are connected. Without an explicit session lifecycle policy and cleanup mechanism, sessions accumulate indefinitely: crashed clients leave orphaned sessions, testing leaves debris, and the tmux server eventually hits its resource limits or becomes confusing to operate.

**Why it happens:**
The "persist sessions" feature is implemented but the "garbage collect orphaned sessions" feature is deferred. It's unclear when a session should be cleaned up: immediately on client disconnect? After a timeout? Only on explicit stop?

**How to avoid:**
Implement explicit session states: `active` (has connected clients), `idle` (no clients, configured to persist), `orphaned` (no clients, no persistence config, or TTL expired). Run a periodic reaper goroutine that checks idle sessions against configurable TTLs and terminates orphaned sessions via `tmux kill-session`. Expose a `/sessions` endpoint that shows session state and age. Configure `exit-empty off` on the tmux server to prevent it from exiting when all sessions die.

**Warning signs:**
- `tmux ls` shows sessions from days ago that should have been cleaned up
- tmux server memory usage grows continuously in testing
- Session IDs in the gateway's state don't match what tmux reports (state drift)

**Phase to address:** Phase 1 (Session lifecycle design) — define states and TTLs before implementing the persistence feature

---

### Pitfall 10: Tailscale Interface Binding — Gateway Listens on All Interfaces

**What goes wrong:**
Without explicitly binding the gateway's HTTP/WebSocket listener to the Tailscale interface address, it listens on `0.0.0.0` (all interfaces), including the public interface. Even though Tailscale provides encryption, the gateway becomes directly reachable from the local network or (worse) the public internet if firewall rules are misconfigured. This is an unnecessary attack surface for an "internal-only" service.

**Why it happens:**
`net.Listen("tcp", ":8080")` is the default Go idiom. The Tailscale address is not automatically selected by default net listeners.

**How to avoid:**
Look up the Tailscale interface address at startup using the Tailscale local API (`tailscale.LocalClient().Status()`) or by parsing the output of `tailscale ip -4`. Bind the listener to that specific address: `net.Listen("tcp", fmt.Sprintf("%s:8080", tailscaleIP))`. Add a startup check that aborts if the Tailscale interface is not up. As a defense-in-depth measure, also configure `ufw` rules to block the gateway port on non-Tailscale interfaces.

**Warning signs:**
- `ss -tlnp | grep 8080` shows `0.0.0.0:8080` (listening on all interfaces)
- Gateway is reachable from a machine not on the Tailscale network
- No startup check for Tailscale interface availability

**Phase to address:** Phase 1 (Deployment / network binding) — bind correctly from the first deployable build

---

## Technical Debt Patterns

| Shortcut | Immediate Benefit | Long-term Cost | When Acceptable |
|----------|-------------------|----------------|-----------------|
| Hardcode token validation without principal type | Faster auth implementation | Must retrofit all handlers to add scoping; security risk | Never |
| Skip goroutine leak detection in tests | Faster test writing | Goroutine leaks in long-running daemon; eventual OOM | Never for daemon processes |
| Use `tmux capture-pane` for output streaming | Avoids PTY fd complexity | Cannot support interactive TUI apps; must rewrite streaming layer | Never for interactive sessions |
| Single global write to WebSocket without mutex | Simpler code | Race condition panic in production | Never; always use channel writer |
| Store FCM token once, never refresh | Simpler client code | Silent notification failures after app reinstall | Never in production |
| Not setting PTY window size on connect | Faster first connection | All TUI apps render incorrectly; must add protocol message later | MVP demo only |
| `exec.Command("tmux", ...).Run()` without tracking PID | Simple subprocess invocation | Zombie processes accumulate; no ability to kill on session end | Never for long-running sessions |

---

## Integration Gotchas

| Integration | Common Mistake | Correct Approach |
|-------------|----------------|------------------|
| gorilla/websocket | Calling WriteMessage from multiple goroutines | Single writer goroutine draining a channel |
| gorilla/websocket | Not setting read/write deadlines | Always set `SetReadDeadline` / `SetWriteDeadline` to detect dead connections |
| gorilla/websocket | Not implementing ping/pong keepalive | Mobile networks drop idle connections; implement heartbeat |
| creack/pty | Using `pty.Start(cmd)` then ignoring SIGWINCH | Call `pty.Setsize` when receiving resize messages from client |
| FCM HTTP v1 API | Using legacy `key=<apikey>` auth | Use OAuth2 service account; legacy API deprecated and being shut down |
| FCM | Not handling `UNREGISTERED` response | Delete stale token; re-prompt for token on next app open |
| tmux `-S` socket flag | Not setting group ownership on the socket directory | Create directory with group ownership before starting tmux server |
| tmux `server-access` command | Attempting to use it instead of socket permissions for cross-user | `server-access` manages tmux's own ACL list; filesystem permissions on the socket must also be correct for the initial connect |

---

## Performance Traps

| Trap | Symptoms | Prevention | When It Breaks |
|------|----------|------------|----------------|
| Reading PTY in tiny buffers (e.g., 1 byte at a time) | High CPU, high syscall count, noticeable latency in terminal | Read in 4096–32768 byte buffers; use `io.Copy` with default buffer size | Any load; perceptible at interactive use |
| Sending each PTY read as a separate WebSocket frame | High framing overhead; Flutter UI jank from many small renders | Accumulate PTY bytes over a short window (1–5ms) and flush as one frame | Visible at high-throughput output (e.g., `cat large_file`) |
| Allocating new buffers per PTY read without pooling | GC pressure in long-running sessions | Use `sync.Pool` for read buffers | High-throughput output sessions; GC pauses become visible |
| Blocking FCM HTTP call in the hot path | Gateway latency spike on session events | FCM calls must be async (goroutine + channel); never block a session event handler on FCM | Any FCM call; latency is 50–500ms per call |
| tmux `capture-pane` polling for session state | High CPU from repeated tmux subprocess spawning | Use tmux control mode (`tmux -C`) or parse `list-panes` output on change events | Polling interval < 1s becomes CPU-visible |

---

## Security Mistakes

| Mistake | Risk | Prevention |
|---------|------|------------|
| World-readable tmux socket | Any local user on the machine can attach to sessions and read/inject terminal input | Socket permissions `0660`, group ownership, directory permissions `0750` |
| Accepting Bearer tokens without expiry | Stolen token provides permanent access | Human tokens: short TTL (hours) with refresh; service tokens: rotate periodically; validate expiry on every request |
| Not validating tmux session names in API input | Path traversal / command injection into `tmux new-session -s <user-input>` | Allow only `[a-zA-Z0-9_-]` in session names; reject all others |
| Logging full PTY stream content | Terminal output may contain secrets (passwords, API keys typed at prompt) | Never log PTY stream content; log only session lifecycle events |
| Forwarding all environment variables to opencode sessions | Leaks gateway process environment (including service account credentials) to the subprocess | Explicitly set a clean, minimal environment for opencode sessions; do not inherit gateway's `os.Environ()` |
| Tailscale tunnel assumed but not verified at startup | Gateway starts listening before Tailscale is up; may briefly bind to wrong interface | Startup check: verify Tailscale interface exists before binding listener |

---

## UX Pitfalls

| Pitfall | User Impact | Better Approach |
|---------|-------------|-----------------|
| No reconnection logic in Flutter client | Phone screen lock drops WebSocket; user must manually restart session view | Implement exponential backoff reconnect with session state recovery; resume streaming from last position |
| Push notification with no context | "Session needs attention" with no session name/type | Include session name, brief status, and deep link in FCM notification data payload |
| Terminal renders at wrong initial size until first resize | First paint is garbled; user thinks app is broken | Flutter client sends initial terminal dimensions in the WebSocket upgrade request or as the first message on connect |
| No visual indicator of session idle vs. active | User doesn't know if session is waiting for input or processing | Emit structured events with session state (idle/running/waiting_input); Flutter client shows distinct status indicator |
| FCM notification arrives but WebSocket already connected | User receives notification for event they're already watching | Gateway: track connected clients per session; skip FCM if that session already has a connected client |

---

## "Looks Done But Isn't" Checklist

- [ ] **tmux cross-user socket**: Verify `tmux -S <socket_path> list-sessions` works from the openclaw container user — not just the gateway owner
- [ ] **WebSocket concurrency**: Run `go test -race ./...` with concurrent PTY stream + event delivery; no race detector output
- [ ] **PTY resize**: Test phone rotation in Flutter app; `stty size` inside tmux pane matches Flutter viewport dimensions
- [ ] **FCM token refresh**: Reinstall the Flutter app; verify gateway receives the new token and notifications resume
- [ ] **Zombie reaping**: Create and destroy 100 sessions; verify `ps aux | grep defunct` shows 0 entries
- [ ] **Interface binding**: Verify gateway is unreachable from a machine not on the Tailscale network (`curl --interface eth0 http://<tailscale_ip>:8080`)
- [ ] **Session cleanup**: Leave a session with no clients connected for TTL+60s; verify it's removed from `tmux ls` and gateway state
- [ ] **Principal scoping**: Use an openclaw service token to call a human-only endpoint; verify 403 response

---

## Recovery Strategies

| Pitfall | Recovery Cost | Recovery Steps |
|---------|---------------|----------------|
| tmux socket permissions wrong (cross-user blocked) | LOW | Stop tmux server; fix directory/socket permissions; restart; no code changes needed |
| WebSocket concurrent write panic | MEDIUM | Add channel-writer pattern to all WebSocket connections; requires touching streaming and event delivery code |
| PTY window size never propagated | MEDIUM | Add resize message type to protocol; add handler on gateway; add resize listener on Flutter; test end-to-end |
| FCM legacy API deprecation hits | MEDIUM | Migrate to HTTP v1 API + service account auth; update token storage to handle refresh |
| Zombie process accumulation | LOW–MEDIUM | Add `cmd.Wait()` goroutines for all spawned processes; restart daemon to clear existing zombies |
| Stale session accumulation | LOW | Add reaper goroutine with configurable TTL; run cleanup sweep on next deploy |
| Tailscale interface binding wrong | LOW | Change listener bind address; no protocol or data changes |

---

## Pitfall-to-Phase Mapping

| Pitfall | Prevention Phase | Verification |
|---------|------------------|--------------|
| tmux socket cross-user access | Phase 1: Foundation | `tmux -S <socket> ls` from second user succeeds |
| WebSocket concurrent write | Phase 2: PTY streaming | `go test -race` passes with concurrent write test |
| PTY window size not propagated | Phase 2: PTY streaming | `stty size` in pane matches client viewport after resize |
| Wrong streaming mechanism (capture-pane) | Phase 1: Architecture decision | Streaming design document specifies PTY fd or control mode |
| Zombie child processes | Phase 1: Daemon foundation | 100 session create/destroy cycle shows 0 zombies |
| FCM token expiry not handled | Phase 3: Push notifications | App reinstall test confirms notifications resume |
| Two-principal auth not scoped | Phase 2: Auth | Service token rejected on human-only endpoints |
| Flutter partial UTF-8 rendering | Phase 2/4: Streaming + Flutter | CJK/emoji rendering test in xterm.dart widget |
| Session accumulation without cleanup | Phase 1: Session lifecycle design | TTL expiry test shows orphaned sessions cleaned up |
| Tailscale interface binding | Phase 1: Deployment | Gateway unreachable from non-Tailscale network |

---

## Sources

- tmux(1) man page — https://man7.org/linux/man-pages/man1/tmux.1.html (specifically: `-S` socket-path flag, `server-access` command, socket directory permissions)
- unix(7) man page — https://man7.org/linux/man-pages/man7/unix.7.html (pathname socket ownership and permissions, directory execute bit requirement for connect)
- gorilla/websocket pkg.go.dev — https://pkg.go.dev/github.com/gorilla/websocket (Concurrency section: one concurrent reader, one concurrent writer)
- creack/pty GitHub — https://github.com/creack/pty (SetNonblock requirement for Close interrupting Read; Setsize API; SIGWINCH handling in example)
- xterm.dart GitHub — https://github.com/TerminalStudio/xterm.dart (mobile terminal emulator for Flutter; write(bytes) API; v4.0.0 latest)
- Firebase FCM docs — https://firebase.google.com/docs/cloud-messaging/auth-server (HTTP v1 API with OAuth2 service account; legacy API deprecation)
- gorush (reference implementation) — https://github.com/appleboy/gorush (FCM Go integration patterns; token error handling)

---
*Pitfalls research for: Go tmux gateway with cross-user Linux access, PTY/WebSocket streaming, FCM push, Flutter terminal client*
*Researched: 2026-02-23*
