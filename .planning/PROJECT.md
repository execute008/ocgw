# ocgw

## What This Is

A Go-based gateway daemon that manages opencode sessions running in a shared tmux server, exposing them to multiple clients: a Flutter mobile app and a containerized openclaw instance on another user account on the same machine. Clients connect over a Tailscale/tunnel network. The gateway handles session lifecycle (create, monitor, attach, stop), streams terminal output, and pushes notifications when sessions need attention.

## Core Value

Anyone or anything authorized can start, watch, and control an opencode session from anywhere — and sessions keep running whether or not a client is connected.

## Requirements

### Validated

(None yet — ship to validate)

### Active

- [ ] Gateway daemon (Go) manages a shared tmux server accessible across user accounts
- [ ] Sessions can be created, listed, attached to, and stopped via API
- [ ] Terminal output streamed to clients (raw PTY stream for interactive use)
- [ ] Structured JSON events emitted for session status changes (started, needs input, completed)
- [ ] Flutter mobile app with full session lifecycle control (start, monitor, input, stop)
- [ ] Flutter app receives push notifications (FCM) when session needs attention or completes
- [ ] openclaw (different user, containerized) can authenticate and use the gateway API programmatically
- [ ] Two-principal auth: human user token + openclaw service token with different permissions
- [ ] Sessions optionally persist when no clients are connected (configurable per session)
- [ ] Gateway accessible remotely via Tailscale tunnel

### Out of Scope

- Multi-user accounts / user management — two principals only (human + openclaw)
- Web UI — Flutter app covers mobile; terminal clients can use tmux directly
- Session pause/resume — sessions either persist or are terminated, no intermediate state
- opencode protocol parsing — gateway treats opencode as a black box terminal process

## Context

- Machine: Linux, two user accounts — the gateway owner (`exe008`) and the openclaw container user
- opencode: https://github.com/anomalyco/opencode — runs as a terminal process inside tmux panes
- Shared tmux server: single tmux server with a dedicated socket, writable by a shared group — solves cross-user session access without per-user tmux complexity
- Remote access: Tailscale (or similar tunnel) — gateway does not need to handle public internet exposure directly
- Flutter app: custom mobile client, consumes both raw PTY stream and structured events
- Push notifications: FCM for Android/iOS via Flutter

## Constraints

- **Language**: Go — single binary daemon, low resource overhead, good PTY/process management
- **tmux**: shared server via socket with group permissions — must be set up as part of deployment
- **Auth**: two principals (human token + openclaw service token) — no user management complexity in v1
- **Network**: Tailscale tunnel assumed — no TLS termination burden on the gateway in v1 (Tailscale handles it)
- **Platform**: Linux only — no macOS/Windows support needed

## Key Decisions

| Decision | Rationale | Outcome |
|----------|-----------|---------|
| Shared tmux server via socket | Avoids cross-user PTY permission hell; one server, group-accessible socket | — Pending |
| Go for gateway | Single binary, PTY libraries mature (creack/pty), great HTTP/WebSocket | — Pending |
| Hybrid output: raw PTY + structured events | Raw for interactive terminal rendering in Flutter; structured for status/notifications | — Pending |
| Two-principal auth only | openclaw + human; no user management complexity justified in v1 | — Pending |
| Tailscale for remote access | Offloads network security; gateway only needs to listen on Tailscale interface | — Pending |

---
*Last updated: 2026-02-23 after initialization*
