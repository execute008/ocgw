---
phase: 01-foundation
plan: 02
subsystem: infra
tags: [go, tailscale, chi, toml, daemon, config, healthz, http]

# Dependency graph
requires: []
provides:
  - Go module at github.com/execute008/ocgw with all Phase 1 deps
  - internal/config/Config struct + LoadFile with TOML parsing and unknown-key detection
  - cmd/gateway/main.go — Tailscale-bound HTTP daemon with chi router and /healthz
  - config.toml.example — documented configuration template
affects: [01-03, 02-session-rest-api, 03-pty-streaming]

# Tech tracking
tech-stack:
  added:
    - github.com/go-chi/chi/v5@v5.2.5
    - github.com/golang-jwt/jwt/v5@v5.3.1
    - github.com/BurntSushi/toml@v1.6.0
    - tailscale.com@v1.94.2
  patterns:
    - "Config-first startup: LoadFile → validate → use; fail-fast on missing secrets"
    - "Tailscale IP discovery via local.Client.Status() at daemon startup"
    - "chi router with middleware.Logger + middleware.Recoverer as baseline middleware stack"
    - "Protected route group stub (r.Group) for Phase 2+ auth middleware wiring"
    - "Graceful shutdown via signal.NotifyContext + srv.Shutdown with 5s timeout"

key-files:
  created:
    - go.mod
    - go.sum
    - config.toml.example
    - internal/config/config.go
    - cmd/gateway/main.go
  modified: []

key-decisions:
  - "Go 1.25.5 (not 1.22): tailscale.com@v1.94.2 requires go >= 1.25.5; go toolchain auto-upgraded"
  - "Used local.Client{}.Status(ctx) for Tailscale IP discovery — zero-value Client is valid per pkg.go.dev docs"
  - "Fail-fast config: required fields (human_jwt_secret, openclaw_token) cause os.Exit(1) if missing"
  - "Only Phase 1 deps installed (chi, jwt, toml, tailscale); firebase-admin and creack/pty deferred to later phases"

patterns-established:
  - "All listen addresses use Tailscale IPv4 from discoverTailscaleIP() — never 0.0.0.0"
  - "Config package uses toml.DecodeFile + md.Undecoded() for unknown-key detection"

requirements-completed:
  - INFR-03
  - AUTH-03

# Metrics
duration: 4min
completed: 2026-02-23
---

# Phase 1 Plan 02: Daemon Skeleton Summary

**Go daemon skeleton with Tailscale-exclusive binding, chi router, TOML config loading with unknown-key detection, and /healthz endpoint**

## Performance

- **Duration:** 4 min
- **Started:** 2026-02-23T23:26:42Z
- **Completed:** 2026-02-23T23:30:56Z
- **Tasks:** 2
- **Files modified:** 5 created (go.mod, go.sum, config.toml.example, internal/config/config.go, cmd/gateway/main.go)

## Accomplishments
- Go module initialized at `github.com/execute008/ocgw` with all four Phase 1 dependencies
- `internal/config/config.go`: fail-fast config loading with TOML unknown-key detection and required-field validation
- `cmd/gateway/main.go`: Tailscale IPv4 discovery → bind exclusively to Tailscale address → chi router → `/healthz`
- Graceful SIGINT/SIGTERM shutdown with 5-second timeout
- `config.toml.example` documents all four fields with generation instructions

## Task Commits

Each task was committed atomically:

1. **Task 1: Initialize Go module and install Phase 1 dependencies** - `68f4a83` (feat)
2. **Task 2: Implement config package, Tailscale binding, and daemon skeleton** - `9c3edac` (feat)

**Plan metadata:** `ca3539e` (docs: complete plan)

## Files Created/Modified
- `go.mod` — Module definition at github.com/execute008/ocgw, go 1.25.5, four Phase 1 deps
- `go.sum` — Dependency checksums (includes tailscale transitive deps)
- `config.toml.example` — Documented configuration template with all four fields
- `internal/config/config.go` — Config struct + LoadFile with TOML parsing, unknown-key detection, required-field validation
- `cmd/gateway/main.go` — Daemon entrypoint: config load, Tailscale IP discovery, chi router, /healthz, graceful shutdown

## Decisions Made
- **Go 1.25.5 instead of 1.22:** `tailscale.com@v1.94.2` requires go >= 1.25.5. The go toolchain automatically upgraded from 1.22.0. STACK.md noted "min 1.22" based on chi constraint — tailscale was the binding constraint.
- **Only Phase 1 deps installed:** `firebase.google.com/go/v4` and `creack/pty` skipped — they'll be added when their phases begin (reduces initial module graph size).
- **go mod tidy + explicit sub-package gets:** `tailscale.com` has a large transitive dependency graph; `go mod tidy` alone wasn't sufficient — explicit `go get` for each sub-package (client/local, drive, types/key, etc.) was required to populate go.sum entries.
- **`context.WithTimeout` fix:** Initial draft used bare integer `5` — corrected to `5*time.Second` (Rule 1 auto-fix during implementation).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Corrected context.WithTimeout duration from bare integer to time.Duration**
- **Found during:** Task 2 (daemon skeleton implementation)
- **Issue:** Initial draft used `context.WithTimeout(ctx, 5)` — `5` is 5 nanoseconds, not 5 seconds
- **Fix:** Changed to `5*time.Second` and added `"time"` import
- **Files modified:** cmd/gateway/main.go
- **Verification:** go build + go vet pass
- **Committed in:** 9c3edac (Task 2 commit)

**2. [Rule 3 - Blocking] Go toolchain upgraded from 1.22 to 1.25.5 for tailscale@v1.94.2**
- **Found during:** Task 1 (go get tailscale.com@v1.94.2)
- **Issue:** tailscale.com@v1.94.2 requires go >= 1.25.5; local Go binary is 1.22.0
- **Fix:** `go get` auto-upgraded go directive in go.mod to 1.25.5; downloaded go1.25.7 toolchain. Go 1.22 still installed but module uses 1.25.5 minimum.
- **Files modified:** go.mod
- **Verification:** go build succeeds
- **Committed in:** 68f4a83 (Task 1 commit)

**3. [Rule 3 - Blocking] Explicit tailscale sub-package gets required for go.sum population**
- **Found during:** Task 2 (first go build attempt)
- **Issue:** `go mod tidy` did not populate go.sum entries for tailscale transitive sub-packages (client/local, drive, types/key, syncs, paths, etc.) — build failed with 18 "missing go.sum entry" errors
- **Fix:** Ran explicit `go get tailscale.com/<subpkg>@v1.94.2` for each failing sub-package, then re-ran tidy
- **Files modified:** go.mod, go.sum
- **Verification:** go build + go vet pass cleanly
- **Committed in:** 9c3edac (Task 2 commit)

---

**Total deviations:** 3 auto-fixed (1 bug, 2 blocking)
**Impact on plan:** All auto-fixes necessary for correct operation and compilation. No scope creep.

## Issues Encountered
- Tailscale v1.94.2 has an unusually large transitive dependency graph that requires explicit sub-package fetches in addition to `go mod tidy`. This is a known behavior with Go monorepo-style packages like tailscale.

## User Setup Required
None - no external service configuration required for the daemon skeleton itself. Runtime requires Tailscale to be installed and running.

## Next Phase Readiness
- Gateway binary compiles and binds to Tailscale interface exclusively (INFR-03 ✓)
- Config loading is fail-fast with no hardcoded secrets (AUTH-03 ✓)
- Protected route group stub (`r.Group`) in main.go is the designated wiring point for Phase 2+ auth middleware
- Plan 03 (auth middleware) can proceed — its `internal/auth/` package wires into the route group stub

## Self-Check: PASSED

- ✅ go.mod exists at project root
- ✅ config.toml.example exists with all four fields
- ✅ internal/config/config.go exists
- ✅ cmd/gateway/main.go exists
- ✅ 01-02-SUMMARY.md exists
- ✅ Task commits 68f4a83 and 9c3edac found in git log

---
*Phase: 01-foundation*
*Completed: 2026-02-23*
