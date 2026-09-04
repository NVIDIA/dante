#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
WAIT_SECONDS=${NICO_LOCAL_AGENT_WAIT_SECONDS:-1200}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-$(cat "$STATE_DIR/dante-phases/machine-count" 2>/dev/null || printf '3')}

guest_status() {
  machine=$1
  "$VM_BIN" --state-dir "$STATE_DIR" shell "$machine" -- sh -ec '
    test -f /run/nico-hardware-shim-ready
    systemctl is-active --quiet nico-hardware-shim.service
    systemctl is-active --quiet vm-nico-dpu-scout.service
    systemctl is-active --quiet vm-nico-dhcp-server.service
    systemctl is-active --quiet vm-nico-dpu-agent.service
    test -f /var/lib/vm-nico-scout/completed
    ip -4 -o address show dev admin0 | grep -F "inet 192.168.49." >/dev/null
    test -s /var/lib/hbn/var/support/forge-dhcp/conf/dhcp.yaml
    test -s /var/lib/hbn/var/support/forge-dhcp/conf/host.yaml
    sudo -n openssl verify -CAfile /opt/forge/forge_root.pem /opt/forge/machine_cert.pem >/dev/null
    machine_id=$(sudo -n openssl x509 \
      -in /opt/forge/machine_cert.pem \
      -noout -ext subjectAltName |
      sed -n "s|.*URI:spiffe://[^/]*/[^/]*/machine/\([a-z0-9]*\).*|\1|p")
    test -n "$machine_id"
    printf "%s\n" "$machine_id"
  '
}

number=1
while [ "$number" -le "$MACHINE_COUNT" ]; do
  machine="nico-local-dpu-$number"
  deadline=$(( $(date +%s) + WAIT_SECONDS ))
  while :; do
    status=$(guest_status "$machine" 2>/dev/null || true)
    machine_id=$(printf '%s\n' "$status" | tail -n 1)
    if [ -n "$machine_id" ]; then
      echo "$machine: real Scout discovery completed and dpu-agent enrolled as $machine_id"
      break
    fi
    if [ "$(date +%s)" -ge "$deadline" ]; then
      echo "$machine did not finish PXE installation and dpu-agent enrollment within ${WAIT_SECONDS}s" >&2
      [ -z "$status" ] || printf '%s\n' "$status" >&2
      exit 1
    fi
    sleep 10
  done
  number=$((number + 1))
done

echo "all $MACHINE_COUNT behavioral DPUs completed real Scout discovery and are running enrolled dpu-agent containers"
