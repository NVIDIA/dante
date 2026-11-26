#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# vmctl boot hook for DANTE-topology DPUs and the fabric router (runs on every boot).
# Like DANTE's DPU image: host0 carries no address (the shim bridges it), fabric0 has the
# static EVPN underlay address, admin0 is the OOB/management port.
set -eu

# shellcheck source=/dev/null
. /etc/vm/environment
key=${VM_SSH_AUTHORIZED_KEY:?VM_SSH_AUTHORIZED_KEY is required}
case "$key" in
  ssh-ed25519\ *) ;;
  *)
    echo "VM_SSH_AUTHORIZED_KEY must be an Ed25519 SSH public key" >&2
    exit 1
    ;;
esac
install -d -o vm -g vm -m 0700 /home/vm/.ssh
authorized_keys=/home/vm/.ssh/authorized_keys
test ! -L "$authorized_keys"
# Keep keys added after bring-up, such as an operator's key.
if ! grep -qxF "$key" "$authorized_keys" 2>/dev/null; then
  temporary_key=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
  trap 'rm -f "$temporary_key"' EXIT
  if [ -f "$authorized_keys" ]; then
    cat "$authorized_keys" >"$temporary_key"
  fi
  printf '%s\n' "$key" >>"$temporary_key"
  chown vm:vm "$temporary_key"
  chmod 0600 "$temporary_key"
  mv "$temporary_key" "$authorized_keys"
  trap - EXIT
fi

interface_for_mac() {
  wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
  for address_file in /sys/class/net/*/address; do
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

rename_interface() {
  current=$(interface_for_mac "$1") || {
    echo "interface with MAC $1 was not found" >&2
    exit 1
  }
  if [ "$current" != "$2" ]; then
    ip link set dev "$current" down
    ip link set dev "$current" name "$2"
  fi
  ip link set dev "$2" up
  # udev applies the name at later boots, before OVS and the shim start.
  link_file="/etc/systemd/network/00-dsx-$2.link"
  printf '[Match]\nMACAddress=%s\n\n[Link]\nName=%s\n' "$1" "$2" >"$link_file.new"
  if cmp -s "$link_file.new" "$link_file"; then rm -f "$link_file.new"; else mv -f "$link_file.new" "$link_file"; fi
}

if [ -n "${DPU_HOST_MAC:-}" ]; then
  rename_interface "$DPU_HOST_MAC" host0
  ip address flush dev host0 scope global
fi

if [ -n "${DPU_FABRIC_MAC:-}" ]; then
  : "${DPU_FABRIC_ADDRESS:?DPU_FABRIC_ADDRESS is required with DPU_FABRIC_MAC}"
  rename_interface "$DPU_FABRIC_MAC" fabric0
  ip link set dev fabric0 mtu 9216
  ip address flush dev fabric0 scope global
  ip address add "$DPU_FABRIC_ADDRESS" dev fabric0
fi

if [ -n "${ENDPOINT_MANAGEMENT_MAC:-}" ]; then
  rename_interface "$ENDPOINT_MANAGEMENT_MAC" admin0
  if [ -n "${ENDPOINT_MANAGEMENT_ADDRESS:-}" ]; then
    ip address flush dev admin0 scope global
    ip address add "$ENDPOINT_MANAGEMENT_ADDRESS" dev admin0
  elif [ "${ENDPOINT_MANAGEMENT_DHCP:-false}" = true ]; then
    dhclient -4 -nw admin0
  fi
fi

touch /run/vm-nico-local-node-ready
