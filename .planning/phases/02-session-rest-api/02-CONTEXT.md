# Phase 2: Session REST API - Context

**Gathered:** 2026-02-24
**Status:** Ready for planning

<domain>
## Phase Boundary

Clients can create, list, inspect, and stop opencode sessions via a REST API, with sessions persisting in tmux when no client is connected. This phase delivers the full session lifecycle over REST with auth enforcement. WebSocket streaming (Phase 3), event parsing (Phase 4), and Flutter UI (Phase 5) are out of scope.

Requirements: SESS-01, SESS-02, SESS-03 (REST attach endpoint only), SESS-04, SESS-05

</domain>

<decisions>
## Implementation Decisions

### Session naming & identity
- Server generates short prefixed IDs: `s-` + 6-char random hex (e.g. `s-a1b2c3`)
- Client can optionally provide a display name at creation time
- Display names are non-unique labels — the ID is always the real identifier
- tmux session is named after the server-generated ID (1:1 mapping, e.g. tmux session `s-a1b2c3`)

### Status detection & reporting
- Status is determined by inspecting tmux on each request (no background polling or caching)
- All four statuses implemented in Phase 2: running, idle, needs_input, exited — using tmux capture-pane to parse opencode output for prompt patterns
- `GET /sessions` returns a flat list with embedded details: `{"sessions": [{"id", "name", "status", "workdir", "created_at"}]}`
- `GET /sessions/{id}` returns the same object shape as a list item — no extra detail endpoint

### Session creation behavior
- Working directory is validated (exists + accessible) before tmux session creation; return 400 on invalid path
- `POST /sessions` accepts only `workdir` (required) and `name` (optional) — no extra opencode args or env vars
- Response waits for opencode startup confirmation (short delay) before returning 201 — not fire-and-forget
- Configurable maximum concurrent sessions (set in config file); return 409 when at limit

### Lifecycle edge cases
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

</decisions>

<specifics>
## Specific Ideas

No specific requirements — open to standard approaches

</specifics>

<deferred>
## Deferred Ideas

None — discussion stayed within phase scope

</deferred>

---

*Phase: 02-session-rest-api*
*Context gathered: 2026-02-24*
