# Phase 1: Foundation - Research

**Researched:** 2026-02-23
**Domain:** Go daemon skeleton — shared tmux socket permissions, Tailscale interface binding, config loading, two-principal JWT auth middleware
**Confidence:** HIGH (all primary claims verified against official pkg.go.dev and GitHub docs)

---

## Summary

Phase 1 lays the infrastructure bedrock that all subsequent phases build on. Three concerns are fully independent of each other: (1) the shared tmux socket setup, which must be tested from both user identities before any gateway code is written; (2) the daemon binary skeleton with Tailscale-only binding; and (3) the auth middleware with `Principal` type. Each can be built and tested in isolation, and each is well-supported by existing Go libraries with clear, verified APIs.

The most critical finding is the Tailscale IP discovery approach: `tailscale.com/client/tailscale` is **deprecated** as of Feb 2026; the current authoritative package is `tailscale.com/client/local`. The `local.Client{}.Status(ctx)` method returns `*ipnstate.Status` which contains `TailscaleIPs []netip.Addr` — the exact set of Tailscale IPs for this node. This is the most robust approach (compared to parsing `tailscale ip -4` subprocess output or binding to interface name `tailscale0`) because it uses the local daemon's own state, handles edge cases like multiple IPs, and provides structured error handling if Tailscale is not running.

For config format, TOML with `BurntSushi/toml v1.6.0` is the standard Go daemon choice — `toml.DecodeFile(path, &cfg)` with a typed struct gives strict key validation, good error messages, and zero ambiguity vs. JSON or YAML. The module path should be `github.com/execute008/ocgw` (consistent with prior stack decisions). The minimal Phase 1 package set is: `config`, `auth`, and `cmd/gateway` — three packages that can be fully built and tested without any network or tmux dependency.

**Primary recommendation:** Build and validate the tmux socket cross-user access from both identities (day one, before any Go code), then wire daemon skeleton + config + auth in the order `config` → `auth` → `cmd/gateway`.

---

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|-----------------|
| INFR-01 | Shared tmux server socket at `/run/tmux-shared/opencode.sock` with group-based permissions allowing both exe008 and openclaw container user access | tmux `-S` flag bypasses UID-scoped socket directories; group `ocgateway` with mode 2770; setgid on directory ensures new socket inherits group |
| INFR-03 | Gateway binds to Tailscale network interface only (not 0.0.0.0) | `tailscale.com/client/local` v1.94.2: `local.Client{}.Status(ctx)` → `status.TailscaleIPs[0]`; bind `net.Listen("tcp", ip.String()+":8080")` |
| AUTH-01 | Human user authenticates via JWT bearer token with full access | `golang-jwt/jwt` v5.3.1: `jwt.ParseWithClaims` with `RegisteredClaims` + `WithValidMethods([]string{"HS256"})` + `WithExpirationRequired()`; principal kind = Human |
| AUTH-02 | openclaw authenticates via scoped service token (create, list, attach/read — cannot send keystrokes) | Static bearer token comparison (constant-time); principal kind = Openclaw; permissions set enforced at handler layer — NOT in middleware |
| AUTH-03 | Tokens are configured in a static config file loaded at daemon startup | `BurntSushi/toml` v1.6.0: `toml.DecodeFile("/etc/ocgw/config.toml", &cfg)`; fail-fast on missing file at startup |
</phase_requirements>

---

## Standard Stack

### Core (Phase 1 only)

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `go-chi/chi` | v5.2.5 | HTTP router + middleware composition | stdlib-compatible; middleware chain for auth; no framework lock-in; 21k stars |
| `golang-jwt/jwt` | v5.3.1 | JWT validation for human tokens | 13,419 importers; Jan 28, 2026 release; v5 has strict validation improvements over v4 |
| `BurntSushi/toml` | v1.6.0 | Config file parsing | 36,547 importers; `DecodeFile` supports typed struct with `toml` tags; strict unknown-key detection via `Undecoded()` |
| `tailscale.com/client/local` | v1.94.2 | Tailscale IP discovery at startup | Official Tailscale package; `Status()` → `TailscaleIPs[]netip.Addr`; Feb 13, 2026 |
| `log/slog` (stdlib) | Go 1.21+ | Structured logging | No external dep; correct for daemon at this scale |
| `net/http` (stdlib) | Go stdlib | HTTP server | chi wraps this; `net.Listen` for binding |
| `os/exec` (stdlib) | Go stdlib | tmux subprocess invocation | tmux `-S` socket flag; no Go tmux library exists |

### Supporting (Phase 1)

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `context` (stdlib) | Go stdlib | Request context, goroutine lifecycle | Auth middleware uses `context.WithValue` to attach Principal |
| `crypto/subtle` (stdlib) | Go stdlib | Constant-time token comparison | `subtle.ConstantTimeCompare` for openclaw static token; prevents timing attacks |
| `net/netip` (stdlib) | Go 1.18+ | IP address types | `ipnstate.TailscaleIPs` is `[]netip.Addr`; use `netip.Addr.String()` for bind address |

### Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| `BurntSushi/toml` | `encoding/json` + `.json` file | JSON lacks comments (daemon configs benefit from documented fields); TOML is the Go ecosystem standard for config files |
| `BurntSushi/toml` | `gopkg.in/yaml.v3` | YAML is more complex to parse correctly; TOML is stricter and less surprising for daemon config |
| `tailscale.com/client/local` | Parse `tailscale ip -4` subprocess | Subprocess parsing is brittle; `client/local` is the authoritative Go API with structured error handling |
| `tailscale.com/client/local` | Bind to interface name `tailscale0` | Interface name varies (e.g., `utun3` on macOS); IPs from `client/local` are definitive and portable |
| `jwt.ParseWithClaims` | `go-chi/jwtauth` chi middleware | `jwtauth` adds another dependency; for two distinct token types with custom principal logic, hand-rolling the middleware is clearer |

**Installation:**
```bash
go mod init github.com/execute008/ocgw
go get github.com/go-chi/chi/v5@v5.2.5
go get github.com/golang-jwt/jwt/v5@v5.3.1
go get github.com/BurntSushi/toml@v1.6.0
go get tailscale.com@v1.94.2
```

---

## Architecture Patterns

### Recommended Project Structure (Phase 1 scope only)

```
cmd/
└── gateway/
    └── main.go              # startup: load config, discover Tailscale IP, wire chi, start server

internal/
├── config/
│   └── config.go            # Config struct + LoadFile(path) function
│
├── auth/
│   ├── middleware.go         # RequireAuth() chi middleware — validates JWT or static token
│   ├── principals.go         # Principal type, PrincipalKind enum, Permission set
│   └── require.go           # RequireHuman() / RequireAnyPrincipal() guard helpers
│
└── api/
    └── health.go            # GET /healthz handler (returns 200 + "ok")

go.mod
go.sum
config.toml.example          # documented example config file (not loaded at runtime)
```

> Note: `internal/session/`, `internal/pty/`, etc. are Phase 2+ additions. Phase 1 adds skeleton directories only for what auth middleware needs.

### Pattern 1: Config Loading with Fail-Fast

**What:** Load TOML config at startup; abort if file missing or malformed. No defaults for sensitive values (tokens, socket path).

**When to use:** All daemon startups — config must be explicit, not inferred.

```go
// Source: pkg.go.dev/github.com/BurntSushi/toml — toml.DecodeFile
// internal/config/config.go

type Config struct {
    ListenPort  int    `toml:"listen_port"`
    SocketPath  string `toml:"tmux_socket_path"`
    HumanJWTSecret  string `toml:"human_jwt_secret"`
    OpenclawtToken  string `toml:"openclaw_token"`
    TailscaleInterface string `toml:"tailscale_interface"` // optional override
}

func LoadFile(path string) (*Config, error) {
    var cfg Config
    md, err := toml.DecodeFile(path, &cfg)
    if err != nil {
        return nil, fmt.Errorf("loading config %s: %w", path, err)
    }
    // Detect unknown keys — fail on typos
    if undecoded := md.Undecoded(); len(undecoded) > 0 {
        return nil, fmt.Errorf("unknown config keys: %v", undecoded)
    }
    // Validate required fields
    if cfg.HumanJWTSecret == "" {
        return nil, fmt.Errorf("human_jwt_secret is required")
    }
    if cfg.OpenclawtToken == "" {
        return nil, fmt.Errorf("openclaw_token is required")
    }
    if cfg.SocketPath == "" {
        cfg.SocketPath = "/run/tmux-shared/opencode.sock"
    }
    return &cfg, nil
}
```

### Pattern 2: Tailscale IP Discovery at Startup

**What:** Use `tailscale.com/client/local` to look up the Tailscale IPv4 at daemon startup. Abort if Tailscale is not running.

**When to use:** Daemon startup, before binding the HTTP listener.

**Key API verified:** `ipnstate.Status.TailscaleIPs []netip.Addr` — direct field on the status struct.

```go
// Source: pkg.go.dev/tailscale.com/client/local — local.Client.Status
//         pkg.go.dev/tailscale.com/ipn/ipnstate — Status.TailscaleIPs
// cmd/gateway/main.go

import (
    "tailscale.com/client/local"
    "net/netip"
)

func discoverTailscaleIP(ctx context.Context) (netip.Addr, error) {
    var lc local.Client
    st, err := lc.Status(ctx)
    if err != nil {
        return netip.Addr{}, fmt.Errorf("tailscale not running: %w", err)
    }
    if st.BackendState != "Running" {
        return netip.Addr{}, fmt.Errorf("tailscale state is %q, expected Running", st.BackendState)
    }
    for _, ip := range st.TailscaleIPs {
        if ip.Is4() {
            return ip, nil
        }
    }
    return netip.Addr{}, fmt.Errorf("no IPv4 Tailscale address found")
}

// In main():
tsIP, err := discoverTailscaleIP(ctx)
if err != nil {
    slog.Error("Tailscale startup check failed", "err", err)
    os.Exit(1)
}
listenAddr := fmt.Sprintf("%s:%d", tsIP.String(), cfg.ListenPort)
ln, err := net.Listen("tcp", listenAddr)
```

### Pattern 3: Two-Principal Auth Middleware (Principal Type)

**What:** Single `RequireAuth` middleware that validates either a JWT (human) or a static bearer token (openclaw), attaches a `Principal` with permissions to context. Never collapses both to a boolean.

**When to use:** Every chi route group; wrap the entire router.

**Key API verified:** `jwt.ParseWithClaims`, `jwt.WithValidMethods`, `jwt.WithExpirationRequired` — all present in v5.3.1.

```go
// Source: pkg.go.dev/github.com/golang-jwt/jwt/v5
// internal/auth/principals.go

type PrincipalKind int

const (
    KindHuman    PrincipalKind = iota
    KindOpenclaw
)

type Permission string

const (
    PermCreateSession Permission = "session:create"
    PermListSessions  Permission = "session:list"
    PermAttachSession Permission = "session:attach"
    PermStopSession   Permission = "session:stop"
    PermSendInput     Permission = "session:input" // human-only
)

var (
    HumanPermissions    = []Permission{PermCreateSession, PermListSessions, PermAttachSession, PermStopSession, PermSendInput}
    OpenclawPermissions = []Permission{PermCreateSession, PermListSessions, PermAttachSession}
)

type Principal struct {
    Kind        PrincipalKind
    Permissions []Permission
}

func (p Principal) Can(perm Permission) bool {
    for _, pp := range p.Permissions {
        if pp == perm {
            return true
        }
    }
    return false
}

// Context key (unexported to prevent collisions)
type contextKey struct{}
var principalCtxKey = contextKey{}

func PrincipalFromCtx(ctx context.Context) (Principal, bool) {
    p, ok := ctx.Value(principalCtxKey).(Principal)
    return p, ok
}
```

```go
// internal/auth/middleware.go

func RequireAuth(humanSecret, openclawtToken string) func(http.Handler) http.Handler {
    parser := jwt.NewParser(
        jwt.WithValidMethods([]string{"HS256"}),
        jwt.WithExpirationRequired(),
    )
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            authHeader := r.Header.Get("Authorization")
            if authHeader == "" {
                http.Error(w, "unauthorized", http.StatusUnauthorized)
                return
            }
            if !strings.HasPrefix(authHeader, "Bearer ") {
                http.Error(w, "unauthorized", http.StatusUnauthorized)
                return
            }
            tokenStr := strings.TrimPrefix(authHeader, "Bearer ")

            // Try static openclaw token first (constant-time comparison)
            if subtle.ConstantTimeCompare([]byte(tokenStr), []byte(openclawtToken)) == 1 {
                p := Principal{Kind: KindOpenclaw, Permissions: OpenclawPermissions}
                ctx := context.WithValue(r.Context(), principalCtxKey, p)
                next.ServeHTTP(w, r.WithContext(ctx))
                return
            }

            // Try JWT (human token)
            token, err := parser.ParseWithClaims(tokenStr, &jwt.RegisteredClaims{},
                func(t *jwt.Token) (any, error) {
                    return []byte(humanSecret), nil
                },
            )
            if err != nil || !token.Valid {
                http.Error(w, "unauthorized", http.StatusUnauthorized)
                return
            }
            p := Principal{Kind: KindHuman, Permissions: HumanPermissions}
            ctx := context.WithValue(r.Context(), principalCtxKey, p)
            next.ServeHTTP(w, r.WithContext(ctx))
        })
    }
}
```

```go
// internal/auth/require.go — per-handler permission guard

func RequirePermission(perm Permission) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            p, ok := PrincipalFromCtx(r.Context())
            if !ok {
                http.Error(w, "unauthorized", http.StatusUnauthorized)
                return
            }
            if !p.Can(perm) {
                http.Error(w, "forbidden", http.StatusForbidden)
                return
            }
            next.ServeHTTP(w, r.WithContext(r.Context()))
        })
    }
}
```

### Pattern 4: Shared tmux Socket Setup

**What:** One-time host setup (as root or via systemd ExecStartPre). Gateway starts the tmux server with the `-S` flag. All gateway tmux calls use `-S /run/tmux-shared/opencode.sock`.

**Exact command sequence:**

```bash
# One-time setup (as root)
groupadd ocgateway
usermod -aG ocgateway exe008
usermod -aG ocgateway <openclaw-username>     # UNKNOWN — see Open Questions
newgrp ocgateway                              # or re-login for group to take effect

# Create directory: owned by exe008, group ocgateway, setgid
mkdir -p /run/tmux-shared
chown exe008:ocgateway /run/tmux-shared
chmod 2770 /run/tmux-shared
# Verify: stat /run/tmux-shared should show: drwxrws--- exe008 ocgateway

# Start tmux server (as exe008)
tmux -S /run/tmux-shared/opencode.sock new-session -d -s init
# Socket created: /run/tmux-shared/opencode.sock with group ocgateway, mode 660
# If mode is not 660, set explicitly:
chmod 660 /run/tmux-shared/opencode.sock

# Validation test (as openclaw container user)
tmux -S /run/tmux-shared/opencode.sock ls
# Expected: shows session list — NOT "lost server" or "permission denied"

# Kill init session after validation
tmux -S /run/tmux-shared/opencode.sock kill-session -t init
```

**Why `-S` not `-L`:** `-L name` creates sockets under `TMUX_TMPDIR/tmux-<UID>/` (UID-scoped); `-S /absolute/path` creates the socket at the exact path, allowing a group-owned directory to hold it. Source: tmux(1) man page.

**Handling unknown openclaw UID:** Three options (see Open Questions). For Phase 1, use placeholder approach: document the setup script with a `<openclaw-username>` variable; run the validation test as that user once the UID is known. The gateway code does not need to know the UID — group ownership handles it.

### Pattern 5: Chi Router Wiring (Minimal Phase 1)

```go
// cmd/gateway/main.go (skeleton)
r := chi.NewRouter()
r.Use(chi.Logger)
r.Use(chi.Recoverer)

// Public endpoint (no auth required)
r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
    w.WriteHeader(http.StatusOK)
    w.Write([]byte("ok"))
})

// Protected routes (all future routes go here)
r.Group(func(r chi.Router) {
    r.Use(auth.RequireAuth(cfg.HumanJWTSecret, cfg.OpenclawToken))
    // Phase 2+ routes registered here
})

srv := &http.Server{Addr: listenAddr, Handler: r}
```

### Anti-Patterns to Avoid

- **`isAuthenticated bool` instead of `Principal` type:** Once handlers are written with boolean auth, adding openclaw permission scoping requires touching every handler. Principal type from day one.
- **Hardcoding the socket path, token values, or listen port:** Phase 1 success criterion 5 requires no hardcoded values. Everything through `config.Config`.
- **Using `tailscale.com/client/tailscale`:** This package is deprecated (confirmed Feb 2026 on pkg.go.dev). The new package is `tailscale.com/client/local`.
- **Binding to `0.0.0.0`:** Default Go `net.Listen(":8080")` binds all interfaces. Must bind to the specific Tailscale IP.
- **Checking tmux socket only from exe008:** The cross-user test (from openclaw identity) is the validation that matters. Always test from both users.

---

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| JWT validation | Custom base64 decode + HMAC check | `golang-jwt/jwt` v5 | Dozens of subtle edge cases: alg=none attack, expiry clock skew, claim type coercions; jwt/v5 handles all of them |
| Constant-time token comparison | `==` string comparison | `crypto/subtle.ConstantTimeCompare` | Timing side-channel leaks the token value byte-by-byte under a sufficiently fast network |
| TOML config parsing | Hand-written ini parser | `BurntSushi/toml` | TOML has multiline strings, arrays, nested tables; `Undecoded()` gives free unknown-key detection |
| Tailscale IP lookup | Parse `tailscale ip -4` output | `tailscale.com/client/local` | Subprocess output is not guaranteed stable; `client/local` provides typed, structured status with proper error handling |
| HTTP middleware chain | Custom `http.Handler` wrapper | `go-chi/chi` middleware stack | chi handles ordering, panic recovery, and proper handler execution flow; trivial to add more middleware later |

**Key insight:** In the security domain (JWT, token comparison), hand-rolled solutions introduce timing attacks and spec-compliance gaps. Use the battle-tested libraries.

---

## Common Pitfalls

### Pitfall 1: tmux socket directory permissions — openclaw access blocked silently
**What goes wrong:** Creating the directory with `chmod 770` but without the setgid bit. New sockets created by tmux in the directory won't inherit the `ocgateway` group — they'll have the creator's default group, blocking openclaw.
**Why it happens:** `chmod 770` and `chmod 2770` look similar; the `2` (setgid) is easy to miss.
**How to avoid:** Always use `chmod 2770 /run/tmux-shared`. Verify with `stat /run/tmux-shared` — look for `drwxrws---` (the `s` in group execute position = setgid set). Verify socket after creation: `stat /run/tmux-shared/opencode.sock` should show `srw-rw----` with group `ocgateway`.
**Warning signs:** `tmux -S /run/tmux-shared/opencode.sock ls` fails with "permission denied" from the openclaw user even after adding them to the group.

### Pitfall 2: openclaw UID/username is unknown — group setup can't be completed
**What goes wrong:** The `usermod -aG ocgateway <openclaw-username>` step is left as a placeholder, and Phase 1 "completes" without actually validating cross-user tmux access.
**Why it happens:** openclaw container UID is flagged in STATE.md as an open prerequisite.
**How to avoid:** Resolve openclaw UID before Phase 1 implementation. If truly unknown, use the `getent passwd` or `id` command inside the openclaw container to find the username, then complete the `usermod` step. Do NOT mark Phase 1 complete without running the cross-user tmux test.
**Warning signs:** The openclaw container user isn't in the `ocgateway` group (`groups <openclaw-user>` doesn't list `ocgateway`).

### Pitfall 3: Using deprecated `tailscale.com/client/tailscale` package
**What goes wrong:** Importing the old package compiles with warnings (the `I_Acknowledge_This_API_Is_Unstable` guard variable must be set `true`), leading developers to think the API is just "unstable" rather than deprecated.
**Why it happens:** Training data / documentation may reference the old package.
**How to avoid:** Import `tailscale.com/client/local` exclusively. Confirmed: `tailscale.com/client/tailscale` is deprecated as of v1.94.2 (Feb 13, 2026) — its pkg.go.dev page explicitly says "Deprecated: the official control plane client is available at tailscale.com/client/tailscale/v2" for the control-plane API, and `tailscale.com/client/local` for the LocalAPI (which is what we need).
**Warning signs:** `I_Acknowledge_This_API_Is_Unstable = true` anywhere in the codebase.

### Pitfall 4: `/run` not available on non-systemd distro or tmpfs assumption wrong
**What goes wrong:** `/run` is a tmpfs on systemd-based Linux (Debian, Ubuntu, Fedora, Arch). On Alpine Linux (commonly used for containers), `/run` exists but may not be a tmpfs. On macOS, `/run` doesn't exist at all.
**Why it happens:** The architecture assumed systemd-standard Linux without confirming the target OS.
**How to avoid:** Confirm the target Linux distribution before Phase 1. If the system is Alpine or non-systemd, use `/tmp/tmux-shared/` instead (with the same group permissions) — or mount a tmpfs at `/run/tmux-shared`. The socket path is configurable via config, so this is a deploy-time decision, not a code change.
**Warning signs:** `ls /run` shows the directory is not a tmpfs mount (`df /run` output is from `/dev/root` rather than `tmpfs`).

### Pitfall 5: JWT validation with wrong algorithm whitelist
**What goes wrong:** Using `jwt.Parse` without `jwt.WithValidMethods` allows an attacker to forge a token by using `alg: none` or substituting an asymmetric algorithm for HMAC.
**Why it happens:** The simple `jwt.Parse(tokenStr, keyFunc)` call works but doesn't validate the algorithm claim.
**How to avoid:** Always use `jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}))`. This is the documented security recommendation from golang-jwt/jwt. Source: pkg.go.dev/github.com/golang-jwt/jwt/v5 README — "validate the alg presented is what you expect."
**Warning signs:** `jwt.Parse(tokenStr, func(...) { return secret, nil })` without WithValidMethods.

---

## Code Examples

Verified patterns from official sources:

### TOML config file example (`config.toml`)
```toml
# Source: pkg.go.dev/github.com/BurntSushi/toml v1.6.0 — struct tags + DecodeFile

listen_port = 8080
tmux_socket_path = "/run/tmux-shared/opencode.sock"

# Human JWT: HS256 shared secret (min 32 bytes for security)
human_jwt_secret = "CHANGE_ME_32_BYTE_RANDOM_SECRET"

# openclaw service token: long static bearer token
openclaw_token = "CHANGE_ME_OPENCLAW_STATIC_TOKEN"
```

### JWT token validation (golang-jwt/jwt v5)
```go
// Source: pkg.go.dev/github.com/golang-jwt/jwt/v5 — ParseWithClaims example
parser := jwt.NewParser(
    jwt.WithValidMethods([]string{"HS256"}),
    jwt.WithExpirationRequired(),
)
token, err := parser.ParseWithClaims(tokenStr, &jwt.RegisteredClaims{},
    func(t *jwt.Token) (any, error) {
        // Verify alg is what we expect (belt-and-suspenders with WithValidMethods)
        if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
            return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
        }
        return []byte(humanSecret), nil
    },
)
if err != nil {
    // Sentinel errors: jwt.ErrTokenExpired, jwt.ErrTokenSignatureInvalid, etc.
    return err
}
claims := token.Claims.(*jwt.RegisteredClaims)
_ = claims // use sub, iss, etc. if needed
```

### Tailscale IP discovery (tailscale.com/client/local v1.94.2)
```go
// Source: pkg.go.dev/tailscale.com/client/local — Client.Status
//         pkg.go.dev/tailscale.com/ipn/ipnstate — Status struct (TailscaleIPs []netip.Addr)
var lc local.Client  // zero value is valid
st, err := lc.Status(context.Background())
if err != nil {
    return fmt.Errorf("could not reach tailscaled: %w", err)
}
// st.TailscaleIPs is []netip.Addr — contains all Tailscale IPs for this node
// st.BackendState is "Running", "NeedsLogin", "Stopped", etc.
for _, ip := range st.TailscaleIPs {
    if ip.Is4() {
        // This is the IPv4 Tailscale address (100.x.x.x)
        listenAddr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
        // bind the listener here
        break
    }
}
```

### Constant-time static token comparison
```go
// Source: Go stdlib crypto/subtle
import "crypto/subtle"

// CORRECT: constant-time, prevents timing oracle
if subtle.ConstantTimeCompare([]byte(tokenStr), []byte(configuredToken)) == 1 {
    // authenticated as openclaw
}

// WRONG: string == leaks token length/content via timing
if tokenStr == configuredToken { /* DO NOT USE */ }
```

### TOML DecodeFile with unknown-key validation
```go
// Source: pkg.go.dev/github.com/BurntSushi/toml v1.6.0 — DecodeFile + Undecoded()
var cfg Config
md, err := toml.DecodeFile(path, &cfg)
if err != nil {
    return nil, err
}
if keys := md.Undecoded(); len(keys) > 0 {
    return nil, fmt.Errorf("unknown config keys (typo?): %v", keys)
}
```

---

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| `tailscale.com/client/tailscale` LocalAPI | `tailscale.com/client/local` | ~v1.90 (Sep 2024) | Old package deprecated; new package has full LocalAPI including `Status()` returning `ipnstate.Status` with `TailscaleIPs []netip.Addr` |
| `dgrijalva/jwt-go` | `golang-jwt/jwt/v5` | 2021–2022 | Original abandoned; community fork; v5 has strict validation improvements, breaking changes from v4 |
| FCM legacy HTTP API (API key) | firebase-admin-go v4 (OAuth2) | 2023–2024 | Legacy API deprecated and being shut down; all new FCM uses HTTP v1 with service account |
| `gorilla/websocket` | `coder/websocket` | 2022–2024 | gorilla/websocket no longer actively maintained; coder/websocket is the modern replacement with context support |

**Deprecated/outdated:**
- `tailscale.com/client/tailscale`: Deprecated — use `tailscale.com/client/local` for LocalAPI (daemon status, IPs) and `tailscale.com/client/tailscale/v2` for control-plane API
- `tailscale.com/client/tailscale` `LocalClient` type: Marked `deprecated` on pkg.go.dev v1.94.2 — all methods are aliases for `tailscale.com/client/local.Client`

---

## Open Questions

1. **openclaw container UID/username is unknown**
   - What we know: The openclaw container user must be added to the `ocgateway` group for tmux socket access. STATE.md flags this as a known gap.
   - What's unclear: Is openclaw running as a specific named user (e.g., `openclaw`, `agent`, `ubuntu`) or just a numeric UID?
   - Recommendation: Resolve before beginning Phase 1 implementation. Run `id` or `getent passwd` inside the openclaw container. If the user is created dynamically per-container-run (no stable UID), consider `tmux server-access -a <uid>` as a supplement (tmux 3.2+), though filesystem group permissions are still required for initial socket connect. Document as a setup prerequisite in INFR-01 delivery.

2. **Target Linux distribution and `/run` tmpfs status**
   - What we know: Architecture assumes systemd-based Linux where `/run` is a tmpfs. STATE.md flags this as needing confirmation.
   - What's unclear: Is the host system running systemd? Is `/run` mounted as tmpfs?
   - Recommendation: Verify with `mount | grep /run` on the target system. If not tmpfs, use `/tmp/tmux-shared/` — the socket path is configurable. Either way, the code doesn't need to change; only the config file value changes.

3. **tmux version on target system**
   - What we know: Architecture notes that `#{pane_tty}` requires tmux 3.x+; `server-access` command requires tmux 3.2+. These are Phase 2/3 concerns.
   - What's unclear: The exact tmux version on the host system.
   - Recommendation: Run `tmux -V` on the target system. For Phase 1, only `new-session`, `list-sessions`, and `kill-session` are needed — all work on tmux 2.x+. Record the version for Phase 2 PTY streaming decisions.

4. **go.mod minimum Go version constraint**
   - What we know: Go 1.26 is current; chi v5.2.5 requires Go 1.22+; coder/websocket requires Go 1.21+.
   - What's unclear: Whether the build environment enforces a minimum Go version below 1.22.
   - Recommendation: Set `go 1.22` in go.mod as the minimum (satisfies all Phase 1 dependencies). Upgrade to `go 1.26` if the build environment supports it.

---

## Validation Architecture

*nyquist_validation is not enabled in .planning/config.json — this section is omitted per instructions.*

---

## Sources

### Primary (HIGH confidence)
- `golang-jwt/jwt` v5.3.1 — https://pkg.go.dev/github.com/golang-jwt/jwt/v5 — ParseWithClaims, WithValidMethods, WithExpirationRequired, RegisteredClaims, error sentinels; verified Jan 28, 2026
- `BurntSushi/toml` v1.6.0 — https://pkg.go.dev/github.com/BurntSushi/toml — DecodeFile, Undecoded(), struct tags; verified Dec 18, 2025
- `tailscale.com/client/local` v1.94.2 — https://pkg.go.dev/tailscale.com/client/local — Client.Status(ctx) returning *ipnstate.Status; verified Feb 13, 2026
- `tailscale.com/ipn/ipnstate` v1.94.2 — https://pkg.go.dev/tailscale.com/ipn/ipnstate#Status — Status struct with `TailscaleIPs []netip.Addr`, `BackendState string`; verified Feb 13, 2026
- `tailscale.com/client/tailscale` deprecation — https://pkg.go.dev/tailscale.com/client/tailscale — "Deprecated: the official control plane client is available at tailscale.com/client/tailscale/v2" — confirmed Feb 13, 2026
- `go-chi/chi` v5.2.5 — https://github.com/go-chi/chi/releases/tag/v5.2.5 — middleware stack, Router, Group; verified Feb 2026
- tmux(1) man page — https://man7.org/linux/man-pages/man1/tmux.1.html — `-S socket-path` flag, group socket permissions
- unix(7) man page — https://man7.org/linux/man-pages/man7/unix.7.html — socket directory execute bit requirement

### Secondary (MEDIUM confidence)
- `crypto/subtle.ConstantTimeCompare` — Go stdlib, standard security pattern for bearer token comparison
- setgid directory behavior — Linux kernel behavior; verified against standard Unix permission model

### Tertiary (LOW confidence — needs validation)
- `/run` tmpfs status on target system — not yet confirmed for the specific deployment host
- openclaw container user identity — unknown at research time; flagged as prerequisite

---

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — all library versions verified against official pkg.go.dev as of Feb 2026; deprecation status confirmed
- Architecture: HIGH — pattern verified against official API signatures; tmux `-S` flag is documented; chi middleware composition is textbook
- Pitfalls: HIGH — pitfalls 1-5 all sourced from official documentation (tmux man page, golang-jwt security advisory, Go stdlib crypto/subtle docs)
- Open questions: 4 gaps identified; 3 are operational/environmental (not code issues), 1 is a critical prerequisite (openclaw UID)

**Research date:** 2026-02-23
**Valid until:** 2026-04-23 (60 days — stable library ecosystem; Tailscale API is flagged as unstable so check for client/local changes before implementation)
