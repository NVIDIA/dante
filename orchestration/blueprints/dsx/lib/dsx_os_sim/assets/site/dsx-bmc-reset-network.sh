#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Runs in a BMC guest (dsx-bmc-reset-network.service). A BMC factory reset restarts the BMC, so its NIC goes away and
# its DHCP client starts again without a lease. bmc-mock's VM backend restores only the BMC's own state: the guest
# keeps its lease, and the controller that reset the BMC sees no DHCP from it until an ordinary renewal.
#
# bmc-mock counts factory resets in its saved state (factory_reset_generation). When that count rises and the BMC NIC
# is on DHCP, this takes the NIC down, drops its addresses and lease, brings it up and restarts its DHCP client. With
# no address and no lease left, the next DHCP message from the NIC is a new request, never a renewal. A BMC on a
# static address (the simulator's bootstrap addressing) is left as is. Each reset is written to events.log.
set -eu

state_file=${DSX_BMC_STATE_FILE:-/var/lib/vm-bmc-mock/accounts.json}
record_dir=${DSX_BMC_RESET_NETWORK_DIR:-/var/lib/dsx-bmc-reset-network}
environment=${DSX_BMC_ENVIRONMENT:-/etc/vm/environment}
net_dir=${DSX_BMC_NET_DIR:-/sys/class/net}
# Seconds between reads of the saved state.
poll=${DSX_BMC_RESET_NETWORK_POLL:-2}
# Seconds the NIC stays up after a reset is seen, so the reset's own HTTP exchange can finish.
grace=${DSX_BMC_RESET_NETWORK_GRACE:-3}
# Seconds the NIC stays down, standing in for the BMC's restart.
outage=${DSX_BMC_RESET_NETWORK_OUTAGE:-5}
# Seconds to wait for a new lease before recording that none arrived (the controller may be withholding it).
lease_wait=${DSX_BMC_RESET_NETWORK_LEASE_WAIT:-30}
# Stop after this many reads of the saved state; 0 runs until stopped.
passes=${DSX_BMC_RESET_NETWORK_PASSES:-0}

for value in "$poll" "$grace" "$outage" "$lease_wait" "$passes"; do
  case $value in *[!0-9]*|'') echo "dsx-bmc-reset-network: invalid numeric setting: $value" >&2; exit 2 ;; esac
done

log() { echo "dsx-bmc-reset-network: $*"; }
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }

# The saved factory reset count. Empty while the state cannot be read; 0 for a state saved before any reset. Only the
# count is read: the file also holds the BMC's accounts.
generation() {
  [ -r "$state_file" ] || return 0
  value=$(tr -d '\n' <"$state_file" |
    sed -n 's/.*"factory_reset_generation"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\).*/\1/p') || return 0
  printf '%s\n' "${value:-0}"
}

bmc_interface() {
  # shellcheck source=/dev/null # the guest's own environment file
  mac=$(. "$environment" >/dev/null 2>&1 && printf '%s' "${BMC_MAC:-}") || mac=
  [ -n "$mac" ] || return 1
  wanted=$(printf '%s' "$mac" | tr 'A-F' 'a-f')
  for address_file in "$net_dir"/*/address; do
    [ -r "$address_file" ] || continue
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

addresses() { ip -4 -o address show dev "$1" scope global 2>/dev/null | awk '{print $4}' | tr '\n' ' ' | sed 's/ $//'; }

# dhcp when the NIC's network file asks for DHCPv4, or, without a readable network file, when it holds a leased
# address; static otherwise.
addressing() {
  network_file=$(networkctl status "$1" 2>/dev/null | sed -n 's/^[[:space:]]*Network File:[[:space:]]*//p' | head -n 1)
  if [ -n "$network_file" ] && [ -r "$network_file" ]; then
    if grep -Eiq '^[[:space:]]*DHCP[[:space:]]*=[[:space:]]*(yes|true|ipv4|1|on)[[:space:]]*$' "$network_file"; then
      echo dhcp
    else
      echo static
    fi
  elif ip -4 -o address show dev "$1" scope global 2>/dev/null | grep -qw dynamic; then
    echo dhcp
  else
    echo static
  fi
}

record() { printf '%s\n' "$*" >>"$record_dir/events.log"; }

reset_network() {
  reset=$1
  seen=$(now)
  if ! interface=$(bmc_interface); then
    log "factory reset $reset: the BMC NIC was not found; network left as is"
    record "generation=$reset seen=$seen action=none reason=no-bmc-interface"
    return 0
  fi
  mode=$(addressing "$interface")
  before=$(addresses "$interface")
  if [ "$mode" != dhcp ]; then
    log "factory reset $reset: $interface is on a static address; network left as is"
    record "generation=$reset seen=$seen interface=$interface addressing=$mode action=none before=${before:-none}"
    return 0
  fi
  sleep "$grace"
  if ! ip link set dev "$interface" down; then
    log "factory reset $reset: could not take $interface down; network left as is"
    record "generation=$reset seen=$seen interface=$interface addressing=$mode action=failed reason=link-down"
    return 0
  fi
  down=$(now)
  ip -4 address flush dev "$interface" scope global || true
  sleep "$outage"
  ip link set dev "$interface" up || log "factory reset $reset: could not bring $interface up"
  # A new DHCP client, with no lease to renew or to ask for again.
  networkctl reconfigure "$interface" || log "factory reset $reset: could not restart DHCP on $interface"
  up=$(now)
  dropped=$(addresses "$interface")
  log "factory reset $reset: $interface down $down, up $up, DHCP restarted without a lease (held ${before:-none})"
  after=
  waited=0
  while [ "$waited" -lt "$lease_wait" ]; do
    after=$(addresses "$interface")
    [ -z "$after" ] || break
    sleep 1
    waited=$((waited + 1))
  done
  leased=$(now)
  if [ -n "$after" ]; then
    log "factory reset $reset: $interface leased $after"
  else
    log "factory reset $reset: $interface has no lease after ${lease_wait}s; DHCP keeps asking"
  fi
  record "generation=$reset seen=$seen interface=$interface addressing=$mode action=dhcp-restart before=${before:-none}" \
    "down=$down up=$up after-restart=${dropped:-none} lease=${after:-none} lease-checked=$leased"
}

install -d -m 0700 "$record_dir"
baseline_file=$record_dir/generation
count=0
while :; do
  current=$(generation)
  if [ -n "$current" ]; then
    if [ ! -s "$baseline_file" ]; then
      # Resets from before this service started are not replayed.
      printf '%s\n' "$current" >"$baseline_file"
      log "watching $state_file from factory reset $current"
    else
      baseline=$(cat "$baseline_file")
      case $baseline in *[!0-9]*|'') baseline=$current ;; esac
      if [ "$current" -gt "$baseline" ]; then
        reset_network "$current"
        printf '%s\n' "$current" >"$baseline_file"
      elif [ "$current" -lt "$baseline" ]; then
        # The BMC's state was replaced (for example, its guest was recreated).
        printf '%s\n' "$current" >"$baseline_file"
        log "saved factory reset count went from $baseline to $current; watching from $current"
      fi
    fi
  fi
  count=$((count + 1))
  [ "$passes" -eq 0 ] || [ "$count" -lt "$passes" ] || break
  sleep "$poll"
done
