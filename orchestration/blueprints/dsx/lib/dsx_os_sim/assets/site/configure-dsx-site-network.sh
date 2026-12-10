#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly vm_bin=${DSX_SITE_OPERATOR_HOME:-$HOME}/src/dante-vm/build/bin/vm
readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly state_dir=${DSX_VMCTL_STATE_DIR:-$root/state}
readonly guest_helper=${DSX_SITE_OPERATOR_HOME:-$HOME}/configure-dsx-guest-network.sh
readonly upstream_interface=$(ip route show default | awk 'NR == 1 { print $5 }')
# The BareMetal container runs no systemd-resolved: its resolver is the Pod's, the cluster DNS.
upstream_dns=$(awk '$1 == "nameserver" { print $2; exit }' /etc/resolv.conf)
[[ $upstream_dns =~ ^[0-9]+(\.[0-9]+){3}$ ]] || { echo 'no IPv4 nameserver in /etc/resolv.conf' >&2; exit 1; }
readonly upstream_dns
# shellcheck source=dsx-parallel.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/dsx-parallel.sh"

export_network() {
  local network=$1 cidr=$2 host_interface
  sudo "$vm_bin" --state-dir "$state_dir" network export "$network" >/dev/null
  host_interface=$("$vm" network inspect --format json "$network" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["host_interface"])')
  sudo ip address replace "$cidr" dev "$host_interface"
  sudo ip link set "$host_interface" up
  printf 'outer %-12s %-18s %s\n' "$network" "$cidr" "$host_interface"
}

# DSX_SITE_ROLES limits a rerun to some units (e.g. "dhs" after recreating it).
readonly roles=" ${DSX_SITE_ROLES:-csc dhs dh dh2 dh3} "
selected() { [[ $roles == *" ${1%%-*} "* ]]; }
# stock_dpu_bmc.units: these units' DPU BMCs run stock BlueField-3 BMC firmware, which no vm shell reaches.
readonly stock_units=" ${DSX_SITE_STOCK_DPU_BMC_UNITS:-} "
stock_bmc() { [[ $1 == *-dpu-bmc && $stock_units == *" ${1%-dpu-bmc} "* ]]; }
# Stock firmware takes its bootstrap address from the site's DHCP (configure-dsx-site-dhcp.sh), not from a file
# written here, and is 32-bit ARM under emulation: its first answer can take DSX_SITE_STOCK_DPU_BMC_BOOT_SECONDS.
readonly stock_boot_seconds=${DSX_SITE_STOCK_DPU_BMC_BOOT_SECONDS:-1200}
[[ $stock_boot_seconds =~ ^[1-9][0-9]*$ ]] || { echo "invalid DSX_SITE_STOCK_DPU_BMC_BOOT_SECONDS" >&2; exit 2; }
slow=()
# Ping attempts for one address: the usual 15, or the stock firmware's boot time for a stock DPU BMC.
attempts() {
  if [[ " ${slow[*]} " == *" $1 "* ]]; then echo $(((stock_boot_seconds + 1) / 2)); else echo 15; fi
}
# Hosts behind their DPUs (DANTE topology) have no admin NIC; NICo addresses them. DPF DPUs have no OS until DPF
# installs the stock BFB, whose oob_net0 leases from NICo.
blank_guest() {
  [[ $("$vm" inspect "$1" | python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])') == nico-local/blank-* ]]
}
blank=()
# A guest whose config drive carries these addresses applied them at boot (dsx-guest-boot.sh network). Wait for that
# to finish and check that the guest still has the address (a rerun after the DHCP hand-off finds another one). When
# the setup failed, the address is gone, or the drive has other values, set them here as for any other guest.
set_at_boot() {
  local guest=$1 expected=$2 cidr=$3 value
  value=$("$vm" inspect "$guest" | python3 -c 'import json,sys; print((json.load(sys.stdin).get("env") or {}).get("DSX_GUEST_NETWORK", ""))')
  [[ -n $value && $value == "$expected" ]] || return 1
  # shellcheck disable=SC2016 # the loop runs in the guest
  "$vm" shell "$guest" -- sh -c 'for i in $(seq 120); do
      systemctl is-active -q dsx-guest-network.service && break
      systemctl is-failed -q dsx-guest-network.service && exit 1
      sleep 1
    done
    systemctl is-active -q dsx-guest-network.service && ip -4 -o address show | grep -qF " $1 "' sh "$cidr" && return 0
  printf 'guest %-14s boot-time address is not in place; setting it now\n' "$guest" >&2
  return 1
}
reachable=(
  10.44.1.11 10.44.1.12 10.44.1.14
  10.44.1.21 10.44.1.22 10.44.1.24
  10.45.1.31 10.45.1.32 10.45.1.34
  10.45.1.41 10.45.1.42 10.45.1.44
  10.45.1.51 10.45.1.52 10.45.1.54
)
# configure_guest sorts each guest: its address, and whether it gets one here. setup_guest then addresses the guests
# that get one, in parallel.
setup=()
declare -A setup_arguments=()
configure_guest() {
  local guest=$1 interface=$2 mac=$3 cidr=$4 gateway=${5:-} dns=${6:-} route=${7:-}
  if stock_bmc "$guest"; then
    slow+=("${cidr%/*}")
    printf 'guest %-14s %-8s %s (bootstrap DHCP lease)\n' "$guest" stock "$cidr"
    return 0
  fi
  if blank_guest "$guest"; then
    blank+=("${cidr%/*}")
    return 0
  fi
  [[ -z $gateway ]] || reachable+=("${cidr%/*}")
  selected "$guest" || return 0
  setup+=("$guest")
  setup_arguments[$guest]="$interface|$mac|$cidr|$gateway|$dns|$route"
}

setup_guest() {
  local guest=$1 interface mac cidr gateway dns route
  IFS='|' read -r interface mac cidr gateway dns route <<<"${setup_arguments[$guest]}"
  if set_at_boot "$guest" "$interface $mac $cidr ${gateway:--} ${dns:--} ${route:--}" "$cidr"; then
    printf 'guest %-14s %-8s %s (set at boot)\n' "$guest" "$interface" "$cidr"
    return 0
  fi
  "$vm" shell "$guest" -- sudo rm -f /tmp/configure-dsx-guest-network.sh
  "$vm" cp "$guest_helper" "$guest:/tmp/configure-dsx-guest-network.sh"
  "$vm" shell "$guest" -- sudo sh /tmp/configure-dsx-guest-network.sh \
    "$interface" "$mac" "$cidr" "$gateway" "$dns" "$route"
  printf 'guest %-14s %-8s %s\n' "$guest" "$interface" "$cidr"
}

# OOB guests route every site network via their OOB gateway, so CSC can reach BMCs and DPUs.
configure_oob_guest() {
  configure_guest "$@" "" "" "10.44.0.0/15,${4%.*}.1"
}

export_network site-admin 10.44.0.1/24
export_network site-oob 10.44.1.1/24
export_network dh-admin 10.45.0.1/24
export_network dh-oob 10.45.1.1/24
# The outer host routes between the site networks.
sudo sysctl -w net.ipv4.ip_forward=1 >/dev/null

configure_guest csc-host enp1s0 02:00:00:01:00:02 10.44.0.13/24 10.44.0.1 "$upstream_dns"
configure_oob_guest csc-dpu-bmc enp1s0 02:00:00:01:00:01 10.44.1.11/24
configure_oob_guest csc-dpu enp0s3 02:00:00:01:00:03 10.44.1.12/24
configure_oob_guest csc-host-bmc enp1s0 02:00:00:01:00:04 10.44.1.14/24

configure_guest dhs-host enp1s0 02:00:00:02:00:02 10.44.0.23/24 10.44.0.1 "$upstream_dns"
configure_oob_guest dhs-dpu-bmc enp1s0 02:00:00:02:00:01 10.44.1.21/24
configure_oob_guest dhs-dpu enp0s3 02:00:00:02:00:03 10.44.1.22/24
configure_oob_guest dhs-host-bmc enp1s0 02:00:00:02:00:04 10.44.1.24/24

configure_guest dh-host enp1s0 02:00:00:03:00:02 10.45.0.33/24 10.45.0.1 "$upstream_dns"
configure_oob_guest dh-dpu-bmc enp1s0 02:00:00:03:00:01 10.45.1.31/24
configure_oob_guest dh-dpu enp0s3 02:00:00:03:00:03 10.45.1.32/24
configure_oob_guest dh-host-bmc enp1s0 02:00:00:03:00:04 10.45.1.34/24

configure_guest dh2-host enp1s0 02:00:00:04:00:02 10.45.0.43/24 10.45.0.1 "$upstream_dns"
configure_oob_guest dh2-dpu-bmc enp1s0 02:00:00:04:00:01 10.45.1.41/24
configure_oob_guest dh2-dpu enp0s3 02:00:00:04:00:03 10.45.1.42/24
configure_oob_guest dh2-host-bmc enp1s0 02:00:00:04:00:04 10.45.1.44/24
configure_guest dh3-host enp1s0 02:00:00:05:00:02 10.45.0.53/24 10.45.0.1 "$upstream_dns"
configure_oob_guest dh3-dpu-bmc enp1s0 02:00:00:05:00:01 10.45.1.51/24
configure_oob_guest dh3-dpu enp0s3 02:00:00:05:00:03 10.45.1.52/24
configure_oob_guest dh3-host-bmc enp1s0 02:00:00:05:00:04 10.45.1.54/24

dsx_parallel setup_guest ${setup[@]+"${setup[@]}"}

# A guest can miss the first ping while its new address settles.
ping_from_host() {
  local attempt
  for ((attempt = $(attempts "$1"); attempt > 0; attempt--)); do
    ping -c 1 -W 2 "$1" >/dev/null && return 0
  done
  echo "guest $1 is unreachable" >&2
  return 1
}

ping_from_csc_host() {
  local attempt
  for ((attempt = $(attempts "$1"); attempt > 0; attempt--)); do
    "$vm" shell csc-host -- ping -c 1 -W 2 "$1" >/dev/null && return 0
  done
  echo "csc-host cannot reach $1" >&2
  return 1
}

# not_blank ADDRESS...: the addresses that are not a blank guest's.
not_blank() {
  local address
  for address in "$@"; do
    if [[ " ${blank[*]} " != *" $address "* ]]; then
      printf '%s\n' "$address"
    fi
  done
}

mapfile -t addresses < <(not_blank "${reachable[@]}")
dsx_parallel ping_from_host ${addresses[@]+"${addresses[@]}"}

# The CSC host must reach every BMC and DPU, as NICo and the bring-up tools run there.
bmc_and_dpu_addresses=(10.44.1.11 10.44.1.12 10.44.1.14 10.44.1.21 10.44.1.22 10.44.1.24
  10.45.1.31 10.45.1.32 10.45.1.34)
bmc_and_dpu_addresses+=(10.45.1.41 10.45.1.42 10.45.1.44)
bmc_and_dpu_addresses+=(10.45.1.51 10.45.1.52 10.45.1.54)
mapfile -t addresses < <(not_blank "${bmc_and_dpu_addresses[@]}")
dsx_parallel ping_from_csc_host ${addresses[@]+"${addresses[@]}"}

echo PASS
