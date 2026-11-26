#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# The BareMetal host's uplink is its Pod interface.
uplink=$(ip route show default | awk 'NR == 1 { print $5 }')
[[ -n $uplink ]] || { echo 'no default route' >&2; exit 1; }
readonly uplink
readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm

command -v iptables >/dev/null 2>&1 || {
  echo 'iptables is unavailable; host prerequisites are incomplete' >&2
  exit 1
}

sudo sysctl -w net.ipv4.ip_forward=1 >/dev/null
# The site and data hall admin networks reach the uplink.
# So does the CSC NICo's admin network, which the fabric router routes onto site-admin.
for entry in site-admin:10.44.0.0/24 dh-admin:10.45.0.0/24 site-admin:10.44.4.0/24; do
  network=${entry%%:*}
  source_cidr=${entry#*:}
  bridge=$($vm network inspect --format json "$network" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["host_interface"])')
  sudo iptables -t nat -C POSTROUTING -s "$source_cidr" -o "$uplink" -j MASQUERADE 2>/dev/null || \
    sudo iptables -t nat -A POSTROUTING -s "$source_cidr" -o "$uplink" -j MASQUERADE
  sudo iptables -C FORWARD -i "$bridge" -o "$uplink" -j ACCEPT 2>/dev/null || \
    sudo iptables -A FORWARD -i "$bridge" -o "$uplink" -j ACCEPT
  sudo iptables -C FORWARD -i "$uplink" -o "$bridge" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT 2>/dev/null || \
    sudo iptables -A FORWARD -i "$uplink" -o "$bridge" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
done

echo PASS
