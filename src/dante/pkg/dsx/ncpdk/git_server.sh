#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Serves the site repository's folder read-only with git daemon under a
# systemd unit, as the SSH user, so a cluster's Argo CD can read the render.
# Idempotent: the unit is rewritten and restarted only when it changed.
# Inputs (environment): GIT_ADDRESS, GIT_PORT, GIT_BASE_DIR, GIT_REPO, GIT_UNIT.
set -euo pipefail

die() { echo "ncpdk-git: $*" >&2; exit 1; }
for tool in git systemctl; do command -v "$tool" >/dev/null || die "$tool is required on the target host"; done
sudo -n true 2>/dev/null || die "passwordless sudo is required to install $GIT_UNIT"
ip -4 addr show to "$GIT_ADDRESS/32" | grep -qF "inet $GIT_ADDRESS/" || die "$GIT_ADDRESS is not an address on this host"
[ -d "$GIT_BASE_DIR/$GIT_REPO/.git" ] || die "$GIT_BASE_DIR/$GIT_REPO is not a Git repository (run the render first)"

unit_file=${UNIT_DIR:-/etc/systemd/system}/$GIT_UNIT
want=$(cat <<UNIT
# Managed by DANTE render-ncpdk-site: serves $GIT_BASE_DIR read-only for the site's Argo CD.
[Unit]
Description=DANTE NCPDK site repository (git daemon)
After=network-online.target
Wants=network-online.target

[Service]
User=$(id -un)
ExecStart=$(command -v git) daemon --reuseaddr --export-all --base-path=$GIT_BASE_DIR --listen=$GIT_ADDRESS --port=$GIT_PORT $GIT_BASE_DIR
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
UNIT
)
if [ -e "$unit_file" ] && ! grep -q '^# Managed by DANTE render-ncpdk-site' "$unit_file"; then
  die "$unit_file exists and was not written by DANTE"
fi
if [ "$(cat "$unit_file" 2>/dev/null || true)" != "$want" ]; then
  printf '%s\n' "$want" | sudo tee "$unit_file" >/dev/null
  sudo systemctl daemon-reload
  sudo systemctl enable "$GIT_UNIT" >/dev/null 2>&1
  sudo systemctl restart "$GIT_UNIT"
  echo "ncpdk-git: $GIT_UNIT installed"
else
  sudo systemctl enable --now "$GIT_UNIT" >/dev/null 2>&1
  echo "ncpdk-git: $GIT_UNIT unchanged"
fi
url="git://$GIT_ADDRESS:$GIT_PORT/$GIT_REPO"
for _ in $(seq 1 30); do
  if git ls-remote "$url" HEAD >/dev/null 2>&1; then
    echo "ncpdk-git: serving $url"
    exit 0
  fi
  sleep 1
done
sudo systemctl status "$GIT_UNIT" --no-pager 2>&1 | tail -n 20 >&2 || true
die "$url does not answer (is another git daemon already listening there?)"
