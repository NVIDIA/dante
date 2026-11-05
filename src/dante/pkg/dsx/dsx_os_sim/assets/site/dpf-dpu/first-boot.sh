#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# vmctl boot hook for the data hall's DPF DPU (runs on every boot). Names the ports as on a BlueField: oob_net0 (the
# OOB/management port, DHCP from netplan), host0 (the host wire), and p0virt/p1virt, the private virtio wires behind
# the emulated mlx5 uplinks; nico-local-native-network names the mlx5 PFs p0 and p1. DPF's bf.cfg configures the rest.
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

# udev applies the names at later boots, before networkd, OVS and DPF's netplan.
name_port() {
  mac=$1 target=$2 mtu=$3
  current=$(interface_for_mac "$mac") || {
    echo "interface with MAC $mac was not found" >&2
    exit 1
  }
  if [ "$current" != "$target" ]; then
    ip link set dev "$current" down
    ip link set dev "$current" name "$target"
  fi
  ip link set dev "$target" mtu "$mtu"
  ip link set dev "$target" up
  link_file="/etc/systemd/network/00-dsx-$target.link"
  printf '[Match]\nMACAddress=%s\n\n[Link]\nName=%s\n' "$mac" "$target" >"$link_file.new"
  if cmp -s "$link_file.new" "$link_file"; then rm -f "$link_file.new"; else mv -f "$link_file.new" "$link_file"; fi
}

name_port "${DPU_OOB_MAC:?DPU_OOB_MAC is required}" oob_net0 1500
name_port "${DPU_WIRE_P0_MAC:?DPU_WIRE_P0_MAC is required}" p0virt 9216
name_port "${DPU_WIRE_P1_MAC:?DPU_WIRE_P1_MAC is required}" p1virt 9216
name_port "${DPU_HOST_MAC:?DPU_HOST_MAC is required}" host0 9000
# The wires and host0 carry no address of their own; HBN and DPF's services own L3.
for port in p0virt p1virt host0; do ip address flush dev "$port"; done
netplan apply

# DPF's telemetry mounts the firmware-control class (DANTE's image check, deferred from the build to the image kernel).
kernel=$(sed -n 's/^kernel=//p' /usr/share/vm/dpu-driver)
[ "$(uname -r)" = "$kernel" ] || { echo "booted $(uname -r), not the DPU kernel $kernel" >&2; exit 1; }
test -d /sys/class/fwctl
touch /run/vm-nico-local-node-ready
