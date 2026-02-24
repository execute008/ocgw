#!/usr/bin/env bash
# install.sh — Complete ocgw installation
#
# Sets up tmux shared socket, builds and installs the gateway binary,
# bootstraps config with auto-generated secrets, installs systemd service,
# and starts the gateway.
#
# Usage:
#   sudo OPENCLAW_USER=openclaw bash scripts/install.sh
#
# Options:
#   OPENCLAW_USER  (required) — username of the openclaw container user
#   REPO_DIR       (optional) — path to the repo; defaults to script's parent dir
#   INSTALL_DIR    (optional) — binary install path; defaults to /usr/local/bin
#   CONFIG_DIR     (optional) — config directory; defaults to /etc/ocgw

set -euo pipefail

# --------------------------------------------------------------------------
# Configuration
# --------------------------------------------------------------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="${REPO_DIR:-$(dirname "$SCRIPT_DIR")}"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
CONFIG_DIR="${CONFIG_DIR:-/etc/ocgw}"
CONFIG_FILE="$CONFIG_DIR/config.toml"

SOCKET_DIR="/run/tmux-shared"
SOCKET_PATH="$SOCKET_DIR/opencode.sock"
GROUP_NAME="ocgateway"
OWNER_USER="exe008"

SERVICE_NAME="ocgw"
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"

# --------------------------------------------------------------------------
# Guards
# --------------------------------------------------------------------------
if [[ $EUID -ne 0 ]]; then
  echo "ERROR: This script must be run as root (sudo)."
  exit 1
fi

if [[ -z "${OPENCLAW_USER:-}" ]]; then
  echo ""
  echo "ERROR: Set OPENCLAW_USER variable before running this script."
  echo ""
  echo "  Usage: sudo OPENCLAW_USER=openclaw bash scripts/install.sh"
  echo ""
  exit 1
fi

echo "================================================================"
echo " ocgw installer"
echo "================================================================"
echo ""
echo "  Repo:           $REPO_DIR"
echo "  Binary:         $INSTALL_DIR/gateway"
echo "  Config:         $CONFIG_FILE"
echo "  Socket:         $SOCKET_PATH"
echo "  Owner:          $OWNER_USER"
echo "  Openclaw user:  $OPENCLAW_USER"
echo ""

# --------------------------------------------------------------------------
# Step 1: Create group ocgateway
# --------------------------------------------------------------------------
echo "[1/10] Creating group '$GROUP_NAME' (if not exists)..."
groupadd -f "$GROUP_NAME"
echo "       Done."

# --------------------------------------------------------------------------
# Step 2: Add users to group
# --------------------------------------------------------------------------
echo "[2/10] Adding '$OWNER_USER' and '$OPENCLAW_USER' to group '$GROUP_NAME'..."
usermod -aG "$GROUP_NAME" "$OWNER_USER"
if id "$OPENCLAW_USER" &>/dev/null; then
  usermod -aG "$GROUP_NAME" "$OPENCLAW_USER"
  echo "       Both users added."
else
  echo "       WARNING: '$OPENCLAW_USER' not found on this system. Add manually when available."
fi

# --------------------------------------------------------------------------
# Step 3: Create tmux socket directory
# --------------------------------------------------------------------------
echo "[3/10] Creating socket directory '$SOCKET_DIR'..."
mkdir -p "$SOCKET_DIR"
chown "$OWNER_USER:$GROUP_NAME" "$SOCKET_DIR"
chmod 2770 "$SOCKET_DIR"
echo "       Done (drwxrws--- $OWNER_USER:$GROUP_NAME)."

# --------------------------------------------------------------------------
# Step 4: Start tmux server on shared socket
# --------------------------------------------------------------------------
echo "[4/10] Starting tmux server on shared socket..."
if sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" list-sessions &>/dev/null; then
  echo "       tmux server already running."
else
  rm -f "$SOCKET_PATH"
  sudo -u "$OWNER_USER" tmux -S "$SOCKET_PATH" new-session -d -s init 2>/dev/null || true
fi

if [[ -S "$SOCKET_PATH" ]]; then
  chmod 660 "$SOCKET_PATH"
  echo "       Socket ready at $SOCKET_PATH (srw-rw----)."
else
  echo "       WARNING: Socket not created. tmux server may have failed to start."
fi

# --------------------------------------------------------------------------
# Step 5: Build gateway binary
# --------------------------------------------------------------------------
echo "[5/10] Building gateway binary..."
(cd "$REPO_DIR" && go build -o "$INSTALL_DIR/gateway" ./cmd/gateway/)
echo "       Installed to $INSTALL_DIR/gateway"

# --------------------------------------------------------------------------
# Step 6: Build ocgwctl binary
# --------------------------------------------------------------------------
echo "[6/10] Building ocgwctl binary..."
(cd "$REPO_DIR" && go build -o "$INSTALL_DIR/ocgwctl" ./cmd/ocgwctl/)
echo "       Installed to $INSTALL_DIR/ocgwctl"

# --------------------------------------------------------------------------
# Step 7: Bootstrap config (auto-generates secrets + initial JWT)
# --------------------------------------------------------------------------
echo "[7/10] Bootstrapping configuration..."
mkdir -p "$CONFIG_DIR"
chown "$OWNER_USER:$GROUP_NAME" "$CONFIG_DIR"
chmod 750 "$CONFIG_DIR"

if [[ -f "$CONFIG_FILE" ]]; then
  echo "       Config already exists at $CONFIG_FILE — skipping bootstrap."
  echo "       Generating fresh JWT token..."
  # Generate a new token even if config exists
  sudo -u "$OWNER_USER" "$INSTALL_DIR/gateway" token -config "$CONFIG_FILE"
else
  # Run the gateway once to trigger bootstrap — it will create the config,
  # generate secrets, sign the initial JWT, print it, then we stop it.
  # The bootstrap happens in loadOrBootstrap() before Tailscale discovery,
  # so we need to let it run briefly.
  sudo -u "$OWNER_USER" "$INSTALL_DIR/gateway" -config "$CONFIG_FILE" &
  GW_PID=$!
  # Give it a moment to bootstrap and start
  sleep 2
  kill "$GW_PID" 2>/dev/null || true
  wait "$GW_PID" 2>/dev/null || true

  if [[ -f "$CONFIG_FILE" ]]; then
    echo "       Config created at $CONFIG_FILE"
  else
    echo "       ERROR: Config file was not created. Check gateway logs above."
    exit 1
  fi
fi

if [[ -f "$CONFIG_DIR/human.jwt" ]]; then
  echo ""
  echo "       =========================================="
  echo "       Human JWT token saved to:"
  echo "         $CONFIG_DIR/human.jwt"
  echo ""
  echo "       Use with ocgwctl:"
  echo "         cat $CONFIG_DIR/human.jwt"
  echo "       =========================================="
  echo ""
fi

# --------------------------------------------------------------------------
# Step 8: Install systemd service
# --------------------------------------------------------------------------
echo "[8/10] Installing systemd service..."
cat > "$SERVICE_FILE" <<UNIT
[Unit]
Description=ocgw — opencode session management gateway
After=network-online.target tailscaled.service
Wants=network-online.target
Requires=tailscaled.service

[Service]
Type=simple
User=$OWNER_USER
Group=$GROUP_NAME
ExecStart=$INSTALL_DIR/gateway -config $CONFIG_FILE
Restart=on-failure
RestartSec=5

# Ensure tmux socket permissions after any restart (tmux resets to 0600).
ExecStartPre=/usr/bin/chmod 660 $SOCKET_PATH

# Hardening
NoNewPrivileges=true
PrivateTmp=true
# NOTE: ProtectHome and ProtectSystem=strict are omitted because opencode
# needs ~/.local/share/opencode for its data directory, and project workdirs
# may be anywhere on the filesystem.

[Install]
WantedBy=multi-user.target
UNIT

echo "       Service file written to $SERVICE_FILE"

# --------------------------------------------------------------------------
# Step 9: Enable and start
# --------------------------------------------------------------------------
echo "[9/10] Enabling and starting service..."
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
systemctl start "$SERVICE_NAME"

# Give it a moment to start
sleep 1

if systemctl is-active --quiet "$SERVICE_NAME"; then
  echo "       Service is running."
else
  echo "       WARNING: Service failed to start. Check: journalctl -u $SERVICE_NAME"
fi

# --------------------------------------------------------------------------
# Step 10: Verify
# --------------------------------------------------------------------------
echo "[10/10] Verifying installation..."
echo ""

# Get Tailscale IP for verification
TS_IP=$(sudo -u "$OWNER_USER" tailscale ip -4 2>/dev/null || echo "unknown")

echo "  Service status:  $(systemctl is-active $SERVICE_NAME)"
echo "  Gateway binary:  $INSTALL_DIR/gateway"
  echo "  ocgwctl binary:  $INSTALL_DIR/ocgwctl"
echo "  Config file:     $CONFIG_FILE"
echo "  JWT token:       $CONFIG_DIR/human.jwt"
echo "  tmux socket:     $SOCKET_PATH"
echo "  Tailscale IP:    $TS_IP"
echo ""
echo "================================================================"
echo " Installation complete!"
echo "================================================================"
echo ""
echo "  Test locally:"
echo "    curl http://$TS_IP:8080/healthz"
echo ""
echo "  Use ocgwctl from any Tailscale device:"
echo "    ocgwctl discover"
echo "    ocgwctl sessions"
echo "    ocgwctl"
echo ""
echo "  View logs:"
echo "    journalctl -u $SERVICE_NAME -f"
echo ""
echo "  Renew JWT token (every 30 days):"
echo "    gateway token -config $CONFIG_FILE"
echo ""
