---
phase: quick
plan: 1
subsystem: cli-client
tags: [cli, tailscale, websocket, pty, terminal]
dependency_graph:
  requires: [gateway-healthz, gateway-sessions-api, gateway-stream-api]
  provides: [ocgwctl-binary, tailscale-peer-discovery, terminal-attach]
  affects: []
tech_stack:
  added: [golang.org/x/term]
  patterns: [tailscale-local-client, websocket-pty-bridge, raw-terminal-mode, numbered-list-picker]
key_files:
  created:
    - cmd/ocgwctl/main.go
    - cmd/ocgwctl/config.go
    - cmd/ocgwctl/discover.go
    - cmd/ocgwctl/client.go
    - cmd/ocgwctl/attach.go
    - cmd/ocgwctl/interactive.go
  modified:
    - go.mod
    - go.sum
decisions:
  - Manual os.Args parsing over external CLI framework (only 5 subcommands)
  - Stubs for attach/interactive in Task 1 to allow incremental compilation
  - golang.org/x/term for raw terminal mode (POSIX-only, acceptable for this project)
metrics:
  duration: 3min
  completed: 2026-02-24
---

# Quick Task 1: CLI Client ocgwctl — Tailscale Peer Discovery Summary

**One-liner:** Go CLI binary with Tailscale peer discovery, gateway REST client, raw WebSocket PTY attach, and interactive numbered-list picker menus on stderr.

## What Was Built

### Task 1: Core scaffolding — config, discovery, HTTP client (8155598)

Created `cmd/ocgwctl/` package with four core files:

- **config.go**: `LoadConfig()` loads TOML from `~/.config/ocgwctl/config.toml`. First-run wizard prompts for JWT token and gateway port via stderr. Uses `os.UserConfigDir()` + `os.MkdirAll(dir, 0700)` for secure config storage.

- **discover.go**: `DiscoverGateways()` queries `local.Client{}.Status()` for all online Tailscale peers, then concurrently probes `/healthz` on each with 1-second timeout. Returns sorted `[]Gateway`.

- **client.go**: `GatewayClient` wraps HTTP calls to gateway REST API — `ListSessions`, `CreateSession`, `GetSession`, `DeleteSession`. Sets `Authorization: Bearer` header. Error handling reads response body on status >= 400.

- **main.go**: Subcommand routing via `os.Args[1:]` — `discover`, `sessions`, `new`, `attach`, `help`, plus interactive fallback. `resolveGateway()` auto-selects single gateway or errors with suggestion to use `--gateway`. Signal context via `signal.NotifyContext`.

### Task 2: Terminal attach and interactive picker (83304d9)

- **attach.go**: `Attach()` dials WebSocket at `ws://{ip}:{port}/sessions/{id}/stream` with Bearer auth. Enters raw terminal mode via `term.MakeRaw()`, sends initial resize frame, handles `SIGWINCH` for terminal resize. Bidirectional pump: binary WS frames → stdout, stdin → JSON text frames (`{"type":"input","data":"..."}`). Clean detach on Ctrl+D/EOF. Terminal state always restored via `defer term.Restore()`.

- **interactive.go**: `runInteractive()` flow: discover → pick gateway (auto-select if single) → list sessions → numbered menu with "Create new session" option → attach. `pickFromList()` prints to stderr with retry logic. `promptString()` with default values.

## Verification Results

| Check | Result |
|-------|--------|
| `go build ./cmd/ocgwctl/` | PASS — binary compiles cleanly |
| `go vet ./cmd/ocgwctl/` | PASS — no issues |
| `./ocgwctl help` | PASS — prints usage to stderr |
| All 6 source files exist | PASS |
| Only `golang.org/x/term` added | PASS (upgraded x/sys as transitive) |

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Created stub attach.go and interactive.go for Task 1 compilation**
- **Found during:** Task 1
- **Issue:** main.go references `runInteractive()` and `Attach()` which are defined in Task 2 files. Without stubs, Task 1 cannot compile for verification.
- **Fix:** Created minimal stub files returning "not yet implemented" errors, replaced with full implementations in Task 2.
- **Files modified:** cmd/ocgwctl/attach.go, cmd/ocgwctl/interactive.go

## Commits

| Task | Commit | Description |
|------|--------|-------------|
| 1 | 8155598 | Core scaffolding — config, discovery, HTTP client, subcommand routing |
| 2 | 83304d9 | WebSocket PTY bridge and interactive picker |

## Self-Check: PASSED

All 6 source files exist, both task commits verified, SUMMARY.md present.
