---
status: resolved
trigger: "ocgwctl → Create new session → Error: creating session: HTTP 500: {\"error\":\"failed to create session: tmux new-session: exit status 1\"}"
created: 2026-02-24T00:00:00Z
updated: 2026-02-24T20:45:00Z
---

## Current Focus

hypothesis: CONFIRMED — tmux socket owned by openclaw with 0600 permissions blocks gateway (exe008)
test: verified socket ownership, confirmed Permission Denied
expecting: n/a — resolved
next_action: archive

## Symptoms

expected: ocgwctl creates a new session on the gateway successfully
actual: HTTP 500 error - "failed to create session: tmux new-session: exit status 1"
errors: tmux new-session exits with status 1 (underlying: Permission denied on socket)
reproduction: ocgwctl → select "Create new session" → use defaults
started: when openclaw process recreated the tmux socket with 0600 permissions

## Eliminated

- hypothesis: tmux not installed or missing from PATH
  evidence: tmux binary exists, socket exists, other processes use tmux
  timestamp: 2026-02-24T20:40:00Z

- hypothesis: workdir doesn't exist or is not allowed
  evidence: handler validates workdir before tmux call; /mnt/7h3h04rd/projects exists
  timestamp: 2026-02-24T20:40:00Z

- hypothesis: session ID collision
  evidence: handler retries up to 3 times; no sessions exist currently
  timestamp: 2026-02-24T20:40:00Z

- hypothesis: HTTP request context timeout
  evidence: error is from first tmux command (new-session), not from polling timeout
  timestamp: 2026-02-24T20:40:00Z

## Evidence

- timestamp: 2026-02-24T20:41:00Z
  checked: /run/tmux-shared/opencode.sock ownership and permissions
  found: Socket owned by openclaw:ocgateway with mode 0600 (srw-------)
  implication: exe008 (gateway process owner) cannot access socket

- timestamp: 2026-02-24T20:41:00Z
  checked: tmux -S /run/tmux-shared/opencode.sock list-sessions (as exe008)
  found: "error connecting to /run/tmux-shared/opencode.sock (Permission denied)"
  implication: Directly confirms exe008 cannot use the socket

- timestamp: 2026-02-24T20:41:00Z
  checked: ps aux for gateway and openclaw processes
  found: gateway (PID 213960) runs as exe008; openclaw-gateway (PID 118366) runs as openclaw
  implication: openclaw process started/recreated the tmux server, creating socket as openclaw:0600

- timestamp: 2026-02-24T20:41:00Z
  checked: Code in tmux.go run() and CreateSession()
  found: run() returns output AND error but CreateSession discards output with `_`
  implication: The actual error message ("Permission denied") was silently lost

- timestamp: 2026-02-24T20:41:00Z
  checked: EnsureSocketPermissions at startup
  found: chmod fails silently with only a warning when socket is owned by different user
  implication: Gateway starts happily but cannot actually operate

## Resolution

root_cause: |
  The tmux socket at /run/tmux-shared/opencode.sock is owned by openclaw:ocgateway
  with mode 0600 (owner-only). The gateway process runs as exe008, which cannot access
  the socket despite being in the ocgateway group (group perms are ---).
  
  Something (likely openclaw-gateway process) started a tmux server as the openclaw
  user on the shared socket path, overwriting the previous socket. tmux always creates
  sockets with mode 0600. The gateway's EnsureSocketPermissions() failed to chmod it
  (EPERM — only file owner or root can chmod), but this failure was logged as a
  non-fatal warning, allowing the gateway to start in a broken state.
  
  When ocgwctl requests session creation, the gateway tries to run
  `tmux -S /run/tmux-shared/opencode.sock new-session ...`, tmux fails with
  "Permission denied", exit status 1. The error message was opaque because
  tmux.go's run() output was discarded by CreateSession().

fix: |
  Code changes (3 improvements):
  1. tmux.go run(): Include tmux stderr output in the error message when commands fail.
     Previously `_, err := e.run(...)` lost the real reason. Now the error reads
     "exit status 1: error connecting to ... (Permission denied)" instead of just
     "exit status 1".
  2. tmux.go EnsureSocketPermissions(): Stat the socket first, provide actionable
     error including file owner UID and remediation command when chmod fails.
  3. cmd/gateway/main.go: Distinguish "socket not found" (warning, continue) from
     "socket exists but inaccessible" (fatal, exit). Prevents the gateway from
     starting in a guaranteed-broken state.
  
  Operational fix needed: `sudo chmod 660 /run/tmux-shared/opencode.sock`
  (or restart the tmux server as exe008 via the setup script)

verification: go build ./... passes, go test ./... all pass (8/8 packages)
files_changed:
  - internal/session/tmux.go
  - cmd/gateway/main.go
