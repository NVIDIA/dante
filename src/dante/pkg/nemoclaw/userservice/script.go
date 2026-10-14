// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package userservice supplies remote shell helpers for the root-owned NemoClaw
// installer. Execution and dry-run handling remain with the SSH client.
package userservice

// SudoScript gives root commands the root user bus, never the SSH user's bus.
const SudoScript = `
sudo_cmd() {
  if [ -n "$SUDO_PASSWORD" ]; then
    # Authenticate separately so the command retains its original stdin (for
    # example, a Python script supplied by a heredoc during boot recovery).
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' -v || return $?
  fi
  sudo -n env XDG_RUNTIME_DIR=/run/user/0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus "$@"
}
`

// LifecycleScript prepares the user manager required by current upstream
// gateway units and restores only the host setting introduced by this task.
const LifecycleScript = `
prepare_nemoclaw_user_service() {
  [ -f "$INSTALL_DIR/scripts/lib/openshell-gateway.service.in" ] || return 0
  [ -d /run/systemd/system ] || return 0
  local linger
  linger="$(sudo_cmd loginctl show-user root -p Linger --value 2>/dev/null || true)"
  if [ "$linger" != "yes" ]; then
    : > "$STATE_DIR/root-linger.added"
    sudo_cmd loginctl enable-linger root
  fi
  sudo_cmd systemctl start user@0.service
  sudo_cmd systemctl --user show-environment >/dev/null
  printf '%s\n' " - root user service manager is ready for the NemoClaw gateway"
}

stop_nemoclaw_user_service() {
  local unit=/root/.config/systemd/user/nemoclaw-openshell-gateway.service
  if sudo_cmd test -f "$unit" && sudo_cmd grep -qx '# NEMOCLAW_MANAGED_OPENSHELL_GATEWAY=1' "$unit"; then
    sudo_cmd systemctl --user disable --now nemoclaw-openshell-gateway.service
    sudo_cmd rm -f "$unit"
    sudo_cmd systemctl --user daemon-reload
  fi
}

restore_nemoclaw_user_service() {
  if [ -f "$STATE_DIR/root-linger.added" ]; then
    sudo_cmd loginctl disable-linger root
    rm -f "$STATE_DIR/root-linger.added"
  fi
}
`
