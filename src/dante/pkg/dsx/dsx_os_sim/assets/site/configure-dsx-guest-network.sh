#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

if [ "$#" -lt 3 ] || [ "$#" -gt 6 ]; then
  echo "usage: configure-dsx-guest-network.sh INTERFACE MAC CIDR [GATEWAY] [DNS] [ROUTE_PREFIX,ROUTE_GATEWAY]" >&2
  exit 2
fi

interface_hint=$1
mac=$2
cidr=$3
gateway=${4:-}
dns=${5:-8.8.8.8}
route=${6:-}
interface=
for address_file in /sys/class/net/*/address; do
  [ "$(cat "$address_file")" = "$(printf '%s' "$mac" | tr 'A-F' 'a-f')" ] || continue
  interface=$(basename "$(dirname "$address_file")")
  break
done
[ -n "$interface" ] || {
  echo "interface with MAC $mac was not found (hint: $interface_hint)" >&2
  exit 1
}
name=$(printf '%s' "$interface" | tr -cd 'A-Za-z0-9_.-')
config="/etc/systemd/network/05-dsx-${name}.network"
temporary="/tmp/05-dsx-${name}.network"

if [ -n "$gateway" ]; then
  # Hosts: netplan owns the interface so NKE can move it onto its OVS bridge.
  # The stanza is keyed by the interface name and keeps the MTU, as NKE edits it in place.
  mtu=$(cat "/sys/class/net/$interface/mtu")
  rm -f "$config" /etc/netplan/50-cloud-init.yaml /etc/netplan/50-vm-library.yaml
  networkctl reload
  cat >/etc/netplan/99_config.yaml <<NETPLAN
network:
  version: 2
  ethernets:
    $name:
      match:
        macaddress: "$mac"
      set-name: $name
      mtu: $mtu
      addresses:
        - $cidr
      routes:
        - to: default
          via: $gateway
      nameservers:
        addresses: [$dns]
NETPLAN
  chmod 0600 /etc/netplan/99_config.yaml
  netplan generate
  netplan apply
  exit 0
fi

printf '%s\n' \
  '[Match]' \
  "MACAddress=$mac" \
  '' \
  '[Network]' \
  "Address=$cidr" \
  'LinkLocalAddressing=ipv6' \
  'IPv6AcceptRA=no' >"$temporary"

if [ -n "$route" ]; then
  printf '%s\n' \
    '' \
    '[Route]' \
    "Destination=${route%,*}" \
    "Gateway=${route#*,}" >>"$temporary"
fi

install -m 0644 "$temporary" "$config"
networkctl reload
networkctl reconfigure "$interface" || true
ip address replace "$cidr" dev "$interface"
ip link set "$interface" up
if [ -n "$route" ]; then
  ip route replace "${route%,*}" via "${route#*,}" dev "$interface"
fi
