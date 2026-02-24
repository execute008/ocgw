#!/usr/bin/env bash
# setup-tmux-socket.sh — Idempotent shared tmux socket infrastructure setup
#
# IMPORTANT: Run this script as root or with sudo.
#   sudo OPENCLAW_USER=<username> bash scripts/setup-tmux-socket.sh
#
# WHY -S, NOT -L:
#   tmux -L <name>  creates the socket inside a UID-scoped directory:
#     /tmp/tmux-<UID>/<name>
#   That directory is owned by the tmux server owner (exe008) with mode 0700,
#   so other users cannot open the socket even if they have the path.
#
#   tmux -S <path>  creates the socket at an explicit absolute path.
#   By placing the socket inside a directory owned by a shared group with the
#   setgid bit (mode 2770), every user in that group can both open the socket
#   file and create new sockets in the same directory — enabling true
#   cross-user tmux access without per-user server complexity.
#
# WHY chmod AFTER server start:
#   tmux resets the socket file permissions to 0600 (owner-only) each time
#   the server starts. The fix is to chmod 660 immediately after the server
#   starts — the window is negligible since no other process is connecting
#   at setup time. The tmux 'socket-mode' option does not exist in tmux 3.6a.
#
# This script is idempotent: safe to run multiple times. Each step checks
# current state before making changes.

set -euo pipefail

SOCKET_DIR="/run/tmux-shared"
SOCKET_PATH="$SOCKET_DIR/opencode.sock"
GROUP_NAME="ocgateway"
OWNER_USER="exe008"

# --------------------------------------------------------------------------
# Guard: OPENCLAW_USER must be set
# --------------------------------------------------------------------------
if [[ -z "${OPENCLAW_USER:-}" ]]; then
  echo ""
  echo "ERROR: Set OPENCLAW_USER variable before running this script."
  echo ""
  echo "  How to find the openclaw username:"
  echo "    Run inside the openclaw container:  id"
  echo "    Or:                                 getent passwd | grep openclaw"
  echo "    Or list non-system users:           awk -F: '\$3 >= 1000 {print \$1}' /etc/passwd"
  echo ""
  echo "  Then re-run:"
  echo "    sudo OPENCLAW_USER=<username> bash scripts/setup-tmux-socket.sh"
  echo ""
  exit 1
fi

echo "=== ocgw tmux socket setup ==="
echo "Socket directory : $SOCKET_DIR"
echo "Socket path      : $SOCKET_PATH"
echo "Shared group     : $GROUP_NAME"
echo "Owner user       : $OWNER_USER"
echo "Openclaw user    : $OPENCLAW_USER"
echo ""

# --------------------------------------------------------------------------
# Step 1: Create group ocgateway (idempotent via -f)
# --------------------------------------------------------------------------
echo "[1/10] Creating group '$GROUP_NAME' (if not exists)..."
groupadd -f "$GROUP_NAME"
echo "      Group '$GROUP_NAME' ready."

# --------------------------------------------------------------------------
# Step 2: Add exe008 to the group
# --------------------------------------------------------------------------
echo "[2/10] Adding '$OWNER_USER' to group '$GROUP_NAME'..."
usermod -aG "$GROUP_NAME" "$OWNER_USER"
echo "      Done. (Group membership applies on next login/newgrp)"

# --------------------------------------------------------------------------
# Step 3: Add openclaw user to the group
# --------------------------------------------------------------------------
echo "[3/10] Adding '$OPENCLAW_USER' to group '$GROUP_NAME'..."
if ! id "$OPENCLAW_USER" &>/dev/null; then
  echo "      WARNING: User '$OPENCLAW_USER' does not exist on this system."
  echo "      The openclaw container may use a separate user namespace."
  echo "      Skipping usermod — add the user manually when the container is running."
else
  usermod -aG "$GROUP_NAME" "$OPENCLAW_USER"
  echo "      Done."
fi

# --------------------------------------------------------------------------
# Step 4: Create the socket directory
# --------------------------------------------------------------------------
echo "[4/10] Creating socket directory '$SOCKET_DIR'..."
mkdir -p "$SOCKET_DIR"
echo "      Directory ready."

# --------------------------------------------------------------------------
# Step 5: Set ownership
# --------------------------------------------------------------------------
echo "[5/10] Setting ownership to $OWNER_USER:$GROUP_NAME..."
chown "$OWNER_USER:$GROUP_NAME" "$SOCKET_DIR"
echo "      Done."

# --------------------------------------------------------------------------
# Step 6: Set permissions with setgid (2770 = drwxrws---)
#   - Owner (exe008): rwx
#   - Group (ocgateway): rwx (setgid 's' ensures new files inherit group)
#   - Other: --- (no access)
#   The setgid bit on the directory ensures the socket file created by
#   tmux inherits the 'ocgateway' group, not the user's primary group.
# --------------------------------------------------------------------------
echo "[6/10] Setting permissions to 2770 (setgid drwxrws---)..."
chmod 2770 "$SOCKET_DIR"
echo "      Done."

# --------------------------------------------------------------------------
# Step 7: Verify directory
# --------------------------------------------------------------------------
echo "[7/10] Verifying directory permissions:"
stat "$SOCKET_DIR"
echo ""

# --------------------------------------------------------------------------
# Step 8: Start tmux server as exe008 (if not already running)
#   Uses -S with the absolute socket path (not -L).
# --------------------------------------------------------------------------
echo "[8/10] Starting tmux server as '$OWNER_USER' (if not already running)..."

# Check if a tmux server is already running on this socket
if sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" list-sessions &>/dev/null; then
  echo "      tmux server already running."
else
  # Remove any stale socket file before starting fresh
  rm -f "$SOCKET_PATH"
  sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" new-session -d -s init 2>/dev/null || true
fi

if [[ -S "$SOCKET_PATH" ]]; then
  echo "      tmux server is running. Socket exists at $SOCKET_PATH"
else
  echo "      WARNING: Socket not found at $SOCKET_PATH after server start attempt."
  echo "      The tmux server may not have started. Check: sudo -u $OWNER_USER tmux -S $SOCKET_PATH ls"
fi

# --------------------------------------------------------------------------
# Step 9: Grant tmux server-access to openclaw user
#   tmux 3.6a has an access list — only the server owner and root can
#   connect by default, regardless of socket file permissions. Other users
#   must be explicitly added with `server-access -a <user>`.
#   This is idempotent: adding a user that already has access is a no-op.
# --------------------------------------------------------------------------
echo "[9/10] Granting tmux server-access to '$OPENCLAW_USER'..."
if [[ -S "$SOCKET_PATH" ]]; then
  if sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" server-access -a "$OPENCLAW_USER" 2>/dev/null; then
    echo "      Access granted."
    echo "      Current access list:"
    sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" server-access -l
  else
    echo "      WARNING: Failed to grant access. Run manually:"
    echo "        tmux -S $SOCKET_PATH server-access -a $OPENCLAW_USER"
  fi
else
  echo "      Skipped — tmux server not running."
fi

# --------------------------------------------------------------------------
# Step 10: Set socket file permissions (660 = rw-rw----)
#   tmux resets the socket to 0600 (owner-only) each time the server starts.
#   We chmod 660 immediately after starting so group members can connect.
#   Combined with directory setgid + group ocgateway, any ocgateway member
#   can communicate with the tmux server.
#
#   NOTE: If the tmux server is restarted outside this script (e.g., after
#   a crash), run: chmod 660 /run/tmux-shared/opencode.sock
#   The gateway process itself should do this on startup (Phase 2).
# --------------------------------------------------------------------------
echo "[10/10] Setting socket file permissions to 660..."
if [[ -S "$SOCKET_PATH" ]]; then
  chmod 660 "$SOCKET_PATH"
  echo "      Socket permissions set."
  echo ""
  echo "      Socket stat:"
  stat "$SOCKET_PATH"
else
  echo "      Socket not found — skipping chmod. Start tmux manually then run:"
  echo "        chmod 660 $SOCKET_PATH"
fi

# --------------------------------------------------------------------------
# Summary + verification instructions
# --------------------------------------------------------------------------
echo ""
echo "=== Setup complete ==="
echo ""
echo "Verification commands:"
echo ""
echo "  # Check directory permissions (must show drwxrws--- with group ocgateway):"
echo "  stat $SOCKET_DIR"
echo ""
echo "  # Check socket permissions (must show srw-rw---- with group ocgateway):"
echo "  stat $SOCKET_PATH"
echo ""
echo "  # Test tmux access as $OWNER_USER:"
echo "  tmux -S $SOCKET_PATH ls"
echo ""
echo "  # THE CRITICAL TEST — test as openclaw user (must show same session list):"
echo "  sudo -u $OPENCLAW_USER tmux -S $SOCKET_PATH ls"
echo ""
echo "  # Clean up init session when done:"
echo "  tmux -S $SOCKET_PATH kill-session -t init"
echo ""
echo "NOTE: Group membership changes (usermod) require the user to log out"
echo "      and back in, or run 'newgrp $GROUP_NAME', to take effect."
echo "      In a container, restart the container or start a new shell."
