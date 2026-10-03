#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

. /etc/vm/environment
# A published disk never retains its builder's SSH authorization.
if [ -n "${VM_SSH_AUTHORIZED_KEY:-}" ]; then
  case "$VM_SSH_AUTHORIZED_KEY" in
    ssh-ed25519\ *) ;;
    *) echo "VM_SSH_AUTHORIZED_KEY must be an Ed25519 SSH public key" >&2; exit 1 ;;
  esac
  install -d -o vm -g vm -m 0700 /home/vm/.ssh
  key_file=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
  printf '%s\n' "$VM_SSH_AUTHORIZED_KEY" >"$key_file"
  chown vm:vm "$key_file"
  chmod 0600 "$key_file"
  mv "$key_file" /home/vm/.ssh/authorized_keys
fi
: "${BMC_MAC:?BMC_MAC is required}"
: "${BMC_MACHINE_ROLE:?BMC_MACHINE_ROLE is required}"
: "${BMC_INSTANCE_INDEX:?BMC_INSTANCE_INDEX is required}"
: "${NICO_BMC_IMAGE:?NICO_BMC_IMAGE is required}"

interface_for_mac() {
  wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
  for address_file in /sys/class/net/*/address; do
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

interface=$(interface_for_mac "$BMC_MAC") || {
  echo "BMC interface with MAC $BMC_MAC was not found" >&2
  exit 1
}
egress_interface=
for address_file in /sys/class/net/*/address; do
  candidate=$(basename "$(dirname "$address_file")")
  [ "$candidate" != lo ] || continue
  [ "$candidate" != "$interface" ] || continue
  [ -z "$egress_interface" ] || {
    echo "expected exactly one BMC egress interface, found $egress_interface and $candidate" >&2
    exit 1
  }
  egress_interface=$candidate
done
[ -n "$egress_interface" ] || {
  echo "BMC egress interface was not found" >&2
  exit 1
}
cat >/etc/netplan/90-vm-nico-bmc.yaml <<EOF
network:
  version: 2
  ethernets:
    $interface:
      dhcp4: true
      dhcp-identifier: mac
      dhcp4-overrides:
        route-metric: 100
    $egress_interface:
      dhcp4: true
      dhcp-identifier: mac
      dhcp4-overrides:
        route-metric: 500
EOF
if [ "$BMC_MACHINE_ROLE" = dpu ]; then
  install -d -m 0755 "/etc/systemd/network/10-netplan-$interface.network.d"
  cat >"/etc/systemd/network/10-netplan-$interface.network.d/10-nico-bmc.conf" <<'EOF'
[DHCPv4]
VendorClassIdentifier=NVIDIA/BF/BMC
EOF
fi
netplan apply
if [ -n "${BMC_NTP_SERVER-192.168.50.253}" ]; then
  timedatectl ntp-servers "$interface" "${BMC_NTP_SERVER-192.168.50.253}"
fi
if [ "$BMC_MACHINE_ROLE" = host ]; then
  : "${NICO_REDFISH_HOST_MAC:?NICO_REDFISH_HOST_MAC is required for a host BMC}"
fi
systemctl enable --now vm-nico-bmc.service
