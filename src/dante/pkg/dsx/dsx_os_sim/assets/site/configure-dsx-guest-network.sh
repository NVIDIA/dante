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
# networkctl reconfigure returns before networkd has reapplied the link, and Ubuntu 24.04's networkd (the BMC image)
# first drops addresses it didn't configure: an address set now can vanish before the route is added. Wait for
# networkd to finish the link, then make sure of the address and the route.
setup_state() { networkctl list --no-legend "$interface" 2>/dev/null | awk '{ print $NF }'; }
i=0
while [ "$i" -lt 30 ]; do
  case $(setup_state) in configured | unmanaged | failed | linger) break ;; esac
  sleep 1
  i=$((i + 1))
done
diagnose() {
  echo "configure-dsx-guest-network.sh: $1 on $interface" >&2
  ip -br address show dev "$interface" >&2 || true
  ip route show >&2 || true
  networkctl status --no-pager "$interface" >&2 || true
}
i=0
until ip -4 -o address show dev "$interface" | grep -q " ${cidr} "; do
  [ "$i" -lt 10 ] || { diagnose "address $cidr did not stay"; exit 1; }
  ip address replace "$cidr" dev "$interface"
  ip link set "$interface" up
  sleep 1
  i=$((i + 1))
done
if [ -n "$route" ]; then
  i=0
  until ip route replace "${route%,*}" via "${route#*,}" dev "$interface"; do
    [ "$i" -lt 10 ] || { diagnose "route ${route%,*} via ${route#*,} failed"; exit 1; }
    ip address replace "$cidr" dev "$interface"
    sleep 1
    i=$((i + 1))
  done
fi
