---
phase: 01-foundation
plan: 01
subsystem: infra
tags: [tmux, socket, permissions, bash, setgid, ocgateway, linux]

# Dependency graph
requires: []
provides:
  - Shared tmux socket at /run/tmux-shared/opencode.sock accessible to both exe008 and openclaw (uid=947)
  - Group ocgateway with exe008 and openclaw as members
  - Idempotent setup script scripts/setup-tmux-socket.sh for socket infrastructure
  - Cross-user tmux access verified end-to-end
affects: [02-session-api, 03-pty-streaming, 04-events, 06-hardening]

# Tech tracking
tech-stack:
  added: [tmux 3.6a, bash, ocgateway group]
  patterns:
    - "tmux -S <absolute-path> (not -L) for cross-user socket access"
    - "chmod 660 socket immediately after tmux server start (tmux resets to 0600 on each start)"
    - "setgid directory (chmod 2770) ensures new socket files inherit group"

key-files:
  created: [scripts/setup-tmux-socket.sh]
  modified: []

key-decisions:
  - "Use tmux -S with absolute socket path, never -L: -L creates UID-scoped /tmp/tmux-<UID>/ directories that block cross-user access"
  - "chmod 660 must run immediately after tmux server start: tmux 3.6a resets socket to 0600 on every server start (socket-mode option does not exist in 3.6a)"
  - "Phase 2 gateway must re-chmod socket on startup: the server will restart and reset permissions; gateway startup sequence must include chmod 660"
  - "openclaw user is uid=947(openclaw), gid=947(openclaw) — now member of gid=1002(ocgateway)"

patterns-established:
  - "Socket lifecycle: groupadd → usermod → mkdir -p → chown owner:group → chmod 2770 (setgid) → tmux new-session -d → chmod 660 socket"
  - "All tmux commands in gateway must use -S /run/tmux-shared/opencode.sock, never -L"

requirements-completed: [INFR-01]

# Metrics
duration: ~35min
completed: 2026-02-24
---

# Phase 1 Plan 01: Shared tmux Socket Infrastructure Summary

**Shared tmux socket at `/run/tmux-shared/opencode.sock` with setgid directory (2770) and group `ocgateway` — cross-user access verified between exe008 and openclaw (uid=947) on tmux 3.6a**

## Performance

- **Duration:** ~35 min (includes human-action checkpoint for root execution)
- **Started:** 2026-02-23T23:11:48Z
- **Completed:** 2026-02-24T00:09:38Z
- **Tasks:** 2 (1 auto + 1 checkpoint:human-action)
- **Files modified:** 1

## Accomplishments

- Created idempotent `scripts/setup-tmux-socket.sh` with full socket lifecycle setup (groupadd → usermod → mkdir → chown → chmod 2770 → tmux server start → chmod 660)
- Discovered and documented the tmux 3.6a socket permission reset behavior: tmux resets socket to 0600 on every server start — fixed with immediate chmod 660 after `new-session -d`
- Validated cross-user tmux access end-to-end: openclaw (uid=947) successfully listed sessions via `tmux -S /run/tmux-shared/opencode.sock ls` with no permission error
- Confirmed system prerequisites: tmux 3.6a, /run is tmpfs (systemd standard)

## System Info Discovered

| Item | Value |
|------|-------|
| openclaw username | `openclaw` |
| openclaw UID | 947 |
| openclaw GID | 947 |
| ocgateway GID | 1002 |
| openclaw groups after setup | 947(openclaw), 1002(ocgateway) |
| tmux version | 3.6a |
| /run filesystem | tmpfs (systemd standard — socket directory is non-persistent across reboots; setup script must run on boot) |
| socket-mode option | **Does NOT exist** in tmux 3.6a — chmod-after-start is required |

## Verified Permissions

```
/run/tmux-shared:
  Access: drwxrws---  (2770)
  Owner:  exe008
  Group:  ocgateway

/run/tmux-shared/opencode.sock:
  Access: srw-rw----  (0660)
  Owner:  exe008
  Group:  ocgateway
```

## Task Commits

Each task was committed atomically:

1. **Task 1: Create idempotent setup script** — `b8ba98e` (feat)
2. **Task 2 fix: chmod 660 after server start** — `58b59d2` (fix — deviation auto-fixed during checkpoint)

**Plan metadata:** *(this commit — docs)*

## Files Created/Modified

- `scripts/setup-tmux-socket.sh` — Idempotent shell script: creates ocgateway group, adds both users, creates /run/tmux-shared with setgid, starts tmux server, sets socket to 660. Executable. Has OPENCLAW_USER guard (exits 1 if unset). Explains -S vs -L in comments.

## Decisions Made

- **tmux -S vs -L**: `-L` creates sockets in UID-scoped `/tmp/tmux-<UID>/` directories (mode 0700) — cross-user access is impossible regardless of group membership. `-S <absolute-path>` bypasses this entirely. All gateway tmux commands must use `-S /run/tmux-shared/opencode.sock`.
- **Phase 2 gateway must re-chmod on startup**: Because `/run` is tmpfs, the socket directory does not persist across reboots. The setup script must run at boot (e.g., via systemd ExecStartPre). Additionally, when the tmux server restarts, it resets the socket to 0600 — the gateway process must run `chmod 660 /run/tmux-shared/opencode.sock` as part of its startup sequence.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] tmux 3.6a resets socket permissions to 0600 on server start**
- **Found during:** Task 2 (checkpoint:human-action resolution — running the setup script)
- **Issue:** The plan assumed socket permissions would be preserved after `new-session -d`. In tmux 3.6a, starting the tmux server resets the socket file to 0600 (owner-only). The first script version placed `chmod 660` before `new-session -d`, so the socket was immediately reset to 0600 after the chmod ran. The openclaw user got "access not allowed" because the socket was 0600 when they tried to connect.
- **Root cause diagnosed:** tmux does not have a `socket-mode` config option in 3.6a (that option does not exist). The only reliable solution is to chmod the socket immediately *after* the server starts.
- **Fix:** Moved `chmod 660 "$SOCKET_PATH"` to after `tmux new-session -d` in the script. Also added stale socket cleanup: if the socket file exists but the server is dead, remove it before starting so tmux creates a fresh socket.
- **Files modified:** `scripts/setup-tmux-socket.sh`
- **Verification:** After fix, `stat /run/tmux-shared/opencode.sock` shows `srw-rw----` with group `ocgateway`. `sudo -u openclaw tmux -S /run/tmux-shared/opencode.sock ls` returns session list successfully.
- **Committed in:** `58b59d2` (fix commit)

---

**Total deviations:** 1 auto-fixed (1 bug)
**Impact on plan:** The fix is essential for correctness — the script would silently produce wrong permissions without it. No scope creep. Phase 2 follow-up documented: gateway startup must re-chmod the socket.

## Issues Encountered

- **Initial "access not allowed" for openclaw**: The first script run produced a socket at 0600 rather than 0660. Root cause was tmux's socket permission reset behavior (described above). Diagnosed by checking `stat` output and comparing before/after `new-session -d`. Fixed in commit `58b59d2`.
- **/run is tmpfs**: Socket directory and socket file are non-persistent across reboots. The setup script must be run on every boot. Recommend adding it as a systemd ExecStartPre unit for the gateway service in Phase 6.

## User Setup Required

None — no external service configuration required. Setup script is self-contained and run directly as root.

## Next Phase Readiness

- Cross-user tmux access fully validated — the #1 project risk is resolved. Gateway code can now be written with confidence.
- openclaw identity established: `uid=947(openclaw)`, member of `ocgateway(1002)`
- **Phase 2 note**: Gateway process startup sequence must include `chmod 660 /run/tmux-shared/opencode.sock` after ensuring the tmux server is running (server restart resets socket to 0600)
- **Boot persistence note**: `/run` is tmpfs; setup script must be wired to systemd (Phase 6) or run manually before gateway starts
- Todos resolved: openclaw UID and tmux version both now known

---
*Phase: 01-foundation*
*Completed: 2026-02-24*

## Self-Check: PASSED

- ✅ `scripts/setup-tmux-socket.sh` — exists on disk
- ✅ `.planning/phases/01-foundation/01-01-SUMMARY.md` — exists on disk
- ✅ `b8ba98e` — feat(01-01) commit found in git log
- ✅ `58b59d2` — fix(01-01) commit found in git log
