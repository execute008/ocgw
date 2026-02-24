---
phase: quick
plan: 1
type: execute
wave: 1
depends_on: []
files_modified:
  - cmd/ocgwctl/main.go
  - cmd/ocgwctl/config.go
  - cmd/ocgwctl/discover.go
  - cmd/ocgwctl/client.go
  - cmd/ocgwctl/attach.go
  - cmd/ocgwctl/interactive.go
autonomous: true
requirements: [CLI-01]
must_haves:
  truths:
    - "Running `ocgwctl` with no args launches interactive picker (discover → pick gateway → pick/create session → attach)"
    - "Running `ocgwctl discover` lists online gateways found via Tailscale peer probing"
    - "Running `ocgwctl sessions` lists sessions on a gateway"
    - "Running `ocgwctl new --name X --workdir /path` creates a session on a gateway"
    - "Running `ocgwctl attach <id>` opens a raw terminal WebSocket bridge to a session"
    - "First run prompts for config creation at ~/.config/ocgwctl/config.toml"
    - "Terminal attach sends initial resize frame and handles SIGWINCH"
    - "Ctrl+D or WS close detaches cleanly, restoring terminal state"
  artifacts:
    - path: "cmd/ocgwctl/main.go"
      provides: "Entrypoint: subcommand routing + interactive fallback"
    - path: "cmd/ocgwctl/config.go"
      provides: "Load/save ~/.config/ocgwctl/config.toml, first-run wizard"
    - path: "cmd/ocgwctl/discover.go"
      provides: "Tailscale peer probe via local.Client{}.Status(), returns []Gateway"
    - path: "cmd/ocgwctl/client.go"
      provides: "HTTP client: ListSessions, CreateSession, GetSession, DeleteSession"
    - path: "cmd/ocgwctl/attach.go"
      provides: "WebSocket PTY bridge: raw mode, SIGWINCH, bidirectional pump"
    - path: "cmd/ocgwctl/interactive.go"
      provides: "Numbered-list picker menus printed to stderr"
  key_links:
    - from: "cmd/ocgwctl/main.go"
      to: "cmd/ocgwctl/discover.go"
      via: "discover subcommand and interactive mode call DiscoverGateways()"
      pattern: "DiscoverGateways"
    - from: "cmd/ocgwctl/client.go"
      to: "gateway /sessions endpoints"
      via: "HTTP requests with Bearer token auth"
      pattern: "Authorization.*Bearer"
    - from: "cmd/ocgwctl/attach.go"
      to: "gateway /sessions/{id}/stream"
      via: "WebSocket dial with coder/websocket"
      pattern: "websocket\\.Dial"
    - from: "cmd/ocgwctl/interactive.go"
      to: "cmd/ocgwctl/discover.go + cmd/ocgwctl/client.go"
      via: "interactive picker calls discover then client"
      pattern: "DiscoverGateways|ListSessions|CreateSession"
---

<objective>
Build the `ocgwctl` CLI binary — a Go CLI that discovers ocgw instances on the Tailscale network, manages sessions, and provides raw terminal attach for interactive PTY streaming.

Purpose: Enable any Tailscale device to discover, create, list, and attach to opencode sessions on the gateway — both interactively and via scriptable subcommands.
Output: Complete `cmd/ocgwctl/` package with 6 source files, buildable with `go build ./cmd/ocgwctl/`.
</objective>

<execution_context>
@/home/exe008/.config/Claude/get-shit-done/workflows/execute-plan.md
@/home/exe008/.config/Claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@cmd/gateway/main.go (Tailscale discovery pattern: local.Client{}.Status(), route structure, healthz endpoint)
@internal/handler/stream.go (WebSocket protocol: controlMessage{Type,Data,Cols,Rows}, binary PTY output frames, text JSON input frames)
@internal/handler/session.go (Session API: createRequest{workdir,name}, response shapes, writeJSON patterns)
@internal/handler/deps.go (Handler interfaces — shows API shape the CLI targets)
@internal/session/session.go (Session/SessionWithStatus types, Status enum)
@internal/auth/middleware.go (Auth: Bearer token in Authorization header, HS256 JWT)
@internal/auth/principals.go (Permission model — human JWT has all permissions)
@internal/config/config.go (Config loading pattern with BurntSushi/toml)
@go.mod (Existing deps: tailscale.com, coder/websocket, BurntSushi/toml, golang-jwt/jwt/v5)
</context>

<tasks>

<task type="auto">
  <name>Task 1: Core scaffolding — config, discovery, HTTP client</name>
  <files>
    cmd/ocgwctl/main.go
    cmd/ocgwctl/config.go
    cmd/ocgwctl/discover.go
    cmd/ocgwctl/client.go
  </files>
  <action>
Create `cmd/ocgwctl/` directory with four files:

**config.go** — Config loading and first-run wizard:
- Define `Config` struct with fields: `HumanJWTToken string` (toml: `human_jwt_token`), `GatewayPort int` (toml: `gateway_port`, default 8080).
- `configPath()` returns `~/.config/ocgwctl/config.toml` (use `os.UserConfigDir()` + `/ocgwctl/config.toml`).
- `LoadConfig()` loads from `configPath()`. If file doesn't exist, call `runFirstRunWizard()`.
- `runFirstRunWizard()` prints to stderr: prompts for JWT token (required, no default), gateway port (default 8080). Creates parent dirs with `os.MkdirAll(dir, 0700)`. Writes TOML via `toml.NewEncoder(file).Encode(cfg)`. Returns the new config.
- Use `bufio.NewReader(os.Stdin)` for input; print prompts to stderr so stdout stays clean.

**discover.go** — Tailscale peer discovery:
- Define `Gateway` struct: `Hostname string`, `IP string`, `Port int`.
- `DiscoverGateways(ctx context.Context, port int) ([]Gateway, error)`:
  - Call `local.Client{}.Status(ctx)` (same pattern as `cmd/gateway/main.go:discoverTailscaleIP`).
  - Extract ALL online peers from `st.Peer` map — filter where `peer.Online` is true and `peer.TailscaleIPs` has at least one IPv4.
  - For each online peer, launch a goroutine that does `GET http://{ip}:{port}/healthz` with a 1-second timeout (`http.Client{Timeout: 1*time.Second}`).
  - Use `sync.Mutex` + append to collect results (or channel + select pattern).
  - Any peer responding HTTP 200 with body "ok" is a gateway — add to results.
  - Use `sync.WaitGroup` to wait for all probes.
  - Sort results by hostname for stable output.
  - Return `[]Gateway`.

**client.go** — Thin HTTP client wrapper:
- Define `GatewayClient` struct with `baseURL string` and `token string`.
- `NewGatewayClient(gw Gateway, token string) *GatewayClient` — constructs base URL as `http://{gw.IP}:{gw.Port}`.
- Helper `doRequest(ctx, method, path string, body any) (*http.Response, error)` — sets `Authorization: Bearer {token}`, Content-Type application/json, marshals body if non-nil.
- `ListSessions(ctx) ([]session.SessionWithStatus, error)` — GET /sessions, parse `{"sessions": [...]}` response.
- `CreateSession(ctx, name, workdir string) (*session.SessionWithStatus, error)` — POST /sessions with `{"name":"...","workdir":"..."}`, parse response.
- `GetSession(ctx, id string) (*session.SessionWithStatus, error)` — GET /sessions/{id}.
- `DeleteSession(ctx, id string) error` — DELETE /sessions/{id}.
- Import `github.com/execute008/ocgw/internal/session` for the `SessionWithStatus` type (same repo, shared go.mod).
- Error handling: if response status >= 400, read body and return formatted error including status code and body message.

**main.go** — Entrypoint with subcommand routing:
- Parse `os.Args[1:]` manually (no external CLI framework needed — only 5 subcommands).
- Subcommands: `discover`, `sessions`, `new`, `attach`, `help`.
- No subcommand (or empty args) → launch interactive mode (call `runInteractive(ctx, cfg)` — implemented in Task 2).
- `discover`: Load config, call `DiscoverGateways(ctx, cfg.GatewayPort)`, print table to stdout: `HOSTNAME    IP    PORT`.
- `sessions`: Load config, require `--gateway` flag (IP or hostname) OR if only one gateway found via discovery use it automatically, call `ListSessions`, print table: `ID    NAME    STATUS    CREATED`.
- `new`: Load config, `--name` flag (required), `--workdir` flag (default "."), `--gateway` flag (same logic as sessions), call `CreateSession`, print created session JSON.
- `attach <session-id>`: Load config, `--gateway` flag, call `Attach(ctx, gw, cfg.HumanJWTToken, sessionID)` (implemented in Task 2).
- `help`: Print usage to stderr.
- All subcommands create a `context.Background()` cancelled on SIGINT/SIGTERM via `signal.NotifyContext`.
- Helper `resolveGateway(ctx, cfg, flagValue string) (*Gateway, error)` — if flag given, probe that specific host; if not, discover all and return single result or error if multiple found (suggest --gateway flag).
  </action>
  <verify>
    <automated>cd /home/exe008/oegy && go build ./cmd/ocgwctl/ && go vet ./cmd/ocgwctl/</automated>
    <manual>Run `./ocgwctl help` to see usage output</manual>
  </verify>
  <done>All four files compile, `go vet` passes, `ocgwctl help` prints usage, `ocgwctl discover` attempts Tailscale peer discovery (may fail gracefully if no Tailscale running), config wizard activates when no config file exists.</done>
</task>

<task type="auto">
  <name>Task 2: Terminal attach (WebSocket PTY bridge) and interactive picker</name>
  <files>
    cmd/ocgwctl/attach.go
    cmd/ocgwctl/interactive.go
  </files>
  <action>
**attach.go** — WebSocket PTY bridge with raw terminal mode:
- `Attach(ctx context.Context, gw Gateway, token string, sessionID string) error`:
  - Build WebSocket URL: `ws://{gw.IP}:{gw.Port}/sessions/{sessionID}/stream`.
  - Dial using `websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})`.
  - IMPORTANT: Use `context.Background()` for the Dial (not the signal context) — the WS connection must outlive signal handling. Pass a separate cancellable context for the pump loops.
  - Put stdin into raw mode: `oldState, err := term.MakeRaw(int(os.Stdin.Fd()))` — add `golang.org/x/term` dependency.
  - `defer term.Restore(int(os.Stdin.Fd()), oldState)` to always restore terminal.
  - Send initial resize frame IMMEDIATELY after connect — query terminal size via `term.GetSize(int(os.Stdout.Fd()))`, send JSON text frame: `{"type":"resize","cols":N,"rows":N}`.
  - **Write pump (WS → stdout goroutine):** Loop reading from WS. Binary frames → write directly to `os.Stdout`. Text frames → ignore (or log to file if debug). On error or context cancel, break.
  - **Read pump (stdin → WS goroutine):** Read from `os.Stdin` in a loop (buffer size 1024). On read, send JSON text frame: `{"type":"input","data":"<raw-string>"}` — NOTE: the gateway's `controlMessage.Data` is a plain string field, NOT base64. Send the raw bytes as a string. On EOF (Ctrl+D) or error, close WS gracefully and cancel context.
  - **SIGWINCH handler:** Use `signal.Notify(sigCh, syscall.SIGWINCH)`. On signal, query new size via `term.GetSize()`, send resize frame. Run in its own goroutine.
  - Cleanup: cancel context → both pumps exit → WS closes → terminal restored.
  - Return nil on clean detach, error on unexpected failure.

**interactive.go** — Numbered-list picker (no external TUI dependency):
- All prompts and menus print to `os.Stderr` (keep stdout clean for terminal output).
- `runInteractive(ctx context.Context, cfg *Config) error`:
  1. Call `DiscoverGateways(ctx, cfg.GatewayPort)`.
  2. If 0 gateways → print "No gateways found on Tailscale network" to stderr, exit.
  3. If 1 gateway → auto-select it, print "Found gateway: {hostname} ({ip})" to stderr.
  4. If multiple → call `pickFromList("Select gateway:", gatewayNames)` to get user choice.
  5. Create `GatewayClient` with selected gateway.
  6. Call `ListSessions(ctx)`.
  7. Show menu: numbered list of existing sessions + "[N] Create new session" option at the end.
  8. If user picks existing session → call `Attach(ctx, gw, cfg.HumanJWTToken, session.ID)`.
  9. If user picks "new" → prompt for name (default: "session-N") and workdir (default: "."), call `CreateSession`, then `Attach`.
- `pickFromList(prompt string, items []string) (int, error)`:
  - Print prompt to stderr.
  - Print numbered items: `  [1] item1\n  [2] item2\n` to stderr.
  - Print `> ` prompt to stderr, read line from stdin.
  - Parse as int, validate range, return 0-indexed selection.
  - On invalid input, re-prompt (max 3 retries then error).
- `promptString(label, defaultVal string) string`:
  - Print `{label} [{defaultVal}]: ` to stderr.
  - Read line. If empty, return default.

After both files are complete, run `go get golang.org/x/term` to add the dependency, then run `go mod tidy` to clean up.
  </action>
  <verify>
    <automated>cd /home/exe008/oegy && go get golang.org/x/term && go mod tidy && go build ./cmd/ocgwctl/ && go vet ./cmd/ocgwctl/</automated>
    <manual>Run `./ocgwctl` with no args — should attempt Tailscale discovery and either show picker or "no gateways found"</manual>
  </verify>
  <done>Full CLI builds cleanly: `ocgwctl` with no args runs interactive mode, `ocgwctl attach <id> --gateway <ip>` connects via WebSocket with raw terminal mode, SIGWINCH handling sends resize frames, Ctrl+D detaches cleanly, terminal state is always restored on exit. `golang.org/x/term` added to go.mod.</done>
</task>

</tasks>

<verification>
- `go build ./cmd/ocgwctl/` produces a binary without errors
- `go vet ./cmd/ocgwctl/` reports no issues
- `./ocgwctl help` prints usage information
- `./ocgwctl discover` attempts Tailscale peer discovery (will fail gracefully without Tailscale daemon)
- Binary compiles on Linux (primary target) — uses `syscall.SIGWINCH` (Unix-only, acceptable for this project)
</verification>

<success_criteria>
- All 6 source files in `cmd/ocgwctl/` compile as a single binary
- Subcommands work: `discover`, `sessions`, `new`, `attach <id>`, interactive (no args)
- Config wizard creates `~/.config/ocgwctl/config.toml` on first run
- Discovery probes all online Tailscale peers via `/healthz` with 1s timeout
- HTTP client correctly calls all gateway REST endpoints with Bearer auth
- WebSocket attach enters raw terminal mode, sends initial resize, handles SIGWINCH, pumps stdin↔WS bidirectionally
- Terminal state is ALWAYS restored on exit (defer pattern)
- Interactive picker uses numbered-list menus on stderr
- No new dependencies except `golang.org/x/term`
</success_criteria>

<output>
After completion, create `.planning/quick/1-cli-client-ocgwctl-tailscale-peer-discove/1-SUMMARY.md`
</output>
