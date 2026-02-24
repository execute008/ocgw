---
name: ocgw
description: This skill should be used when openclaw needs to create, manage, or interact with opencode sessions on the gateway. Use when the task involves spinning up an opencode session, checking session status, reading session output, or collaborating on a project through the gateway.
version: 1.0.0
---

# ocgw Integration

Openclaw interacts with the ocgw to create and manage opencode sessions running in tmux on a remote host. The gateway exposes a REST + WebSocket API over Tailscale.

## Connection Details

| Field | Value |
|-------|-------|
| Gateway host | `100.116.43.81` |
| Gateway port | `8080` |
| Base URL | `http://100.116.43.81:8080` |
| Auth header | `Authorization: Bearer <OPENCLAW_TOKEN>` |
| Allowed workdirs | `/mnt/7h3h04rd/projects/*` |

The `OPENCLAW_TOKEN` is set in the environment or provided via configuration. All requests require the `Authorization: Bearer <token>` header.

## Authentication

Openclaw authenticates with a **static bearer token** (not JWT). Include it in every request:

```
Authorization: Bearer <OPENCLAW_TOKEN>
```

## Openclaw Permissions

| Action | Allowed | Endpoint |
|--------|---------|----------|
| Create session | YES | `POST /sessions` |
| List sessions | YES | `GET /sessions` |
| Get session | YES | `GET /sessions/{id}` |
| Read PTY output (stream) | YES | `WS /sessions/{id}/stream` |
| Subscribe to events | YES | `WS /sessions/{id}/events` |
| Send keystrokes | **NO** | Silently dropped on stream WS |
| Stop/delete session | **NO** | Returns 403 |

Openclaw is a **read-only observer** for running sessions. It can create sessions and watch them, but cannot type into them or stop them. The human does that.

## API Reference

### Health Check

```
GET /healthz
# No auth needed
# Returns: 200 "ok"
```

### Create Session

```
POST /sessions
Content-Type: application/json

{
  "name": "descriptive-task-name",
  "workdir": "/mnt/7h3h04rd/projects/my-project"
}
```

**Response (201):**
```json
{
  "id": "s-a1b2c3",
  "name": "descriptive-task-name",
  "workdir": "/mnt/7h3h04rd/projects/my-project",
  "created_at": "2026-02-24T12:00:00Z",
  "status": "idle"
}
```

**Notes:**
- `workdir` MUST be an absolute path under `/mnt/7h3h04rd/projects/`. Relative paths and paths outside allowed dirs return 403.
- `workdir` must exist as a directory on the gateway host.
- The gateway launches `opencode` inside a tmux session and waits up to 10s for it to start.
- Maximum 10 concurrent sessions (returns 409 when full).

**Errors:**
- `400` — missing/invalid workdir or JSON
- `403` — workdir not in allowed directories
- `409` — max sessions reached
- `500` — tmux/opencode startup failure

### List Sessions

```
GET /sessions
```

**Response (200):**
```json
{
  "sessions": [
    {
      "id": "s-a1b2c3",
      "name": "my-task",
      "workdir": "/mnt/7h3h04rd/projects/my-project",
      "created_at": "2026-02-24T12:00:00Z",
      "status": "running"
    }
  ]
}
```

**Session statuses:**
- `running` — opencode is actively processing (output changing)
- `idle` — opencode is waiting at the prompt ("Ask anything")
- `needs_input` — opencode is asking the user a question (Y/N, confirmation, etc.)
- `exited` — opencode process has terminated (pane is dead)

### Get Single Session

```
GET /sessions/{id}
```

Same response format as a single item from the list.

### Stream PTY Output (WebSocket)

```
GET /sessions/{id}/stream
Connection: Upgrade
Upgrade: websocket
```

Once connected:
- **Server sends**: Binary WebSocket frames containing raw terminal output bytes (ANSI escape codes, etc.)
- **Client sends**: Text WebSocket frames with JSON control messages (but openclaw's input messages are **silently dropped**)

This is primarily useful for reading what opencode is outputting in real-time.

### Subscribe to Events (WebSocket)

```
GET /sessions/{id}/events
Connection: Upgrade
Upgrade: websocket
```

Receives JSON events:
```json
{
  "event": "session_needs_input",
  "session_id": "s-a1b2c3",
  "timestamp": "2026-02-24T12:01:00Z",
  "previous_status": "running",
  "current_status": "needs_input"
}
```

**Event types:**
- `session_created` — new session started
- `session_status_changed` — status transition (e.g., idle -> running)
- `session_needs_input` — opencode is waiting for user input
- `session_completed` — opencode finished a task (back to idle)
- `session_exited` — opencode process terminated

## Typical Workflow for Openclaw

### 1. Start a session for a project

```bash
curl -X POST http://100.116.43.81:8080/sessions \
  -H "Authorization: Bearer $OPENCLAW_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"implement-feature-x","workdir":"/mnt/7h3h04rd/projects/my-project"}'
```

### 2. Monitor session status by polling

```bash
curl http://100.116.43.81:8080/sessions \
  -H "Authorization: Bearer $OPENCLAW_TOKEN"
```

### 3. Watch for events (WebSocket)

Connect to `/sessions/{id}/events` to receive real-time status changes. Key events to act on:
- `session_needs_input` — alert the human that opencode needs interaction
- `session_completed` — the task is done, review results
- `session_exited` — something went wrong or opencode was closed

### 4. Read session output (WebSocket)

Connect to `/sessions/{id}/stream` to see raw terminal output. This shows exactly what the human would see if they attached to the tmux session.

## Direct tmux Access

Both `exe008` and `openclaw` are members of the `ocgateway` group which has read/write access to the shared tmux socket. This means openclaw can attach directly to any session via tmux — no API needed for terminal access.

### Shared tmux socket

```
/run/tmux-shared/opencode.sock
```

Permissions: `srw-rw----` owner `exe008`, group `ocgateway` (setgid directory ensures new sockets inherit group).

### Openclaw attaching to a session

```bash
tmux -S /run/tmux-shared/opencode.sock attach-session -t <session-id>
```

This gives full interactive terminal access to the opencode TUI — you can read output, see prompts, and interact directly. This is the **preferred method** for openclaw to collaborate on sessions.

### Useful tmux commands for openclaw

```bash
# List all sessions
tmux -S /run/tmux-shared/opencode.sock list-sessions

# Capture current pane content (non-interactive, good for reading output)
tmux -S /run/tmux-shared/opencode.sock capture-pane -t <session-id> -p

# Send keys to a session (type into opencode)
tmux -S /run/tmux-shared/opencode.sock send-keys -t <session-id> -l "your text here"

# Send special keys (Enter, Escape, etc.)
tmux -S /run/tmux-shared/opencode.sock send-keys -t <session-id> Enter
tmux -S /run/tmux-shared/opencode.sock send-keys -t <session-id> Escape

# Check if pane is dead
tmux -S /run/tmux-shared/opencode.sock display-message -t <session-id> -p '#{pane_dead}'
# Returns "0" (alive) or "1" (dead)
```

### tmux prefix key

The prefix is **Ctrl+]** (not the default Ctrl+B, because opencode's TUI captures Ctrl+B). Detach with `Ctrl+]`, then `D`.

## Collaboration Flow

1. **Openclaw creates a session** via `POST /sessions` with a project workdir
2. **Openclaw can attach** via tmux to interact with opencode directly, or monitor via the API
3. **Human sees it** in `ocgwctl` and can attach to the same session simultaneously
4. **Both can be attached at once** — tmux supports multiple clients on the same session
5. **Openclaw monitors events** via `GET /sessions/{id}/events` (WebSocket) to know when opencode needs attention
6. **Either party detaches** with `Ctrl+]`, `D` — the session keeps running in the background

## Error Handling

- Always check HTTP status codes. Non-2xx means the request failed.
- Error responses are JSON: `{"error": "message"}`
- If a session shows status `exited`, it's dead. Create a new one instead of trying to attach.
- WebSocket connections may close unexpectedly if the session exits — handle reconnection gracefully.
- The gateway binds to Tailscale only — it's not reachable from the public internet.
- If the tmux socket is `0600` instead of `0660`, run `chmod 660 /run/tmux-shared/opencode.sock` — tmux resets permissions on server restart.
