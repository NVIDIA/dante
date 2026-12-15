#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# DOCA OVS's packet pool on a DPF DPU, checked against the port MTUs and healed once (dsx-dpu-ovs-pool-heal.timer).
#
# When an uplink is added to a running DOCA OVS 3.4.0040 and its MTU is raised a moment later, OVS logs
# "p0: the requested 'MTU' configuration cannot be applied on the fly. Restarting the port" and keeps the packet pool
# it made for the 1500 MTU. The uplink and the representors share that pool. OVS then reports the 9216 MTU on every
# port while its receive buffers hold about 2 KiB, and with the software datapath (hw-offload=false, which this site
# sets for the emulated mlx5) every longer frame is dropped or delivered with a corrupt tail: BGP sessions in HBN
# reset whenever an update does not fit. An ovs-vswitchd that starts with the MTU already in its database makes a pool
# of the right size. On a simulated site, a DPU whose OVS had restarted after the MTU change used 11072-byte pool
# elements; one that had not used 2880.
#
# Each run reads the MTU OVS reports for every DOCA port and the element size of the port's pool
# (ovs-appctl netdev-doca/get-mempool-info). A pool is too small when its elements cannot hold the buffer OVS sizes
# for that MTU: the frame (MTU + 26 bytes of Ethernet header, two VLAN tags and CRC) rounded up to 1024 bytes, plus
# 128 bytes of headroom, as upstream OVS sizes its DPDK buffers. That is 2176 bytes for 1500 and 10368 for 9216; both
# elements seen were 704 bytes larger, which is taken to be OVS's own packet structure and is not counted here, so a
# pool is never called too small because of it. When a pool stays too small for DSX_OVS_POOL_HEAL_GRACE seconds, the
# run restarts ovs-vswitchd and waits for the new pool.
#
# It does nothing when hw-offload is not "false" in the OVS database, when OVS is not running, when there is no DOCA
# port yet, or when the pool query is unavailable. It restarts at most DSX_OVS_POOL_HEAL_MAX_RESTARTS times per boot,
# the second no sooner than DSX_OVS_POOL_HEAL_BACKOFF seconds after the first, and then leaves OVS alone. Every
# observation and restart goes to syslog (restarts at warning priority, failures at err) and to
# /var/log/dsx-ovs-pool-heal.log.
set -uo pipefail
export PATH=$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

readonly tag=dsx-ovs-pool-heal
readonly unit=ovs-vswitchd.service
readonly state=${DSX_OVS_POOL_HEAL_STATE:-${RUNTIME_DIRECTORY:-/run/dsx-ovs-pool-heal}}
readonly logfile=${DSX_OVS_POOL_HEAL_LOG:-/var/log/dsx-ovs-pool-heal.log}
readonly grace=${DSX_OVS_POOL_HEAL_GRACE:-30}
readonly settle=${DSX_OVS_POOL_HEAL_SETTLE:-60}
readonly max_restarts=${DSX_OVS_POOL_HEAL_MAX_RESTARTS:-2}
readonly backoff=${DSX_OVS_POOL_HEAL_BACKOFF:-600}

# say PRIORITY MESSAGE: syslog (the journal) and the heal log.
say() {
  logger -t "$tag" -p "daemon.$1" -- "$2" 2>/dev/null || true
  printf '%s %s %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$tag" "$1" "$2" >>"$logfile" 2>/dev/null || true
  printf '%s: %s\n' "$1" "$2" >&2
}

# say_once MARKER PRIORITY MESSAGE: once for each distinct message, until the state directory goes with the boot.
say_once() {
  [[ -e $state/$1 && $(<"$state/$1") == "$3" ]] && return 0
  printf '%s\n' "$3" >"$state/$1"
  say "$2" "$3"
}

# The bytes a pool element must hold for MTU: OVS's buffer for it, without OVS's own packet structure.
needed() {
  printf '%s\n' $((($1 + 26 + 1023) / 1024 * 1024 + 128))
}

# "NAME,MTU" for every DOCA port, largest MTU first. Fails when OVS's database does not answer.
doca_ports() {
  local rows
  rows=$(ovs-vsctl --timeout=5 --no-headings --format=csv --data=bare --columns=name,mtu \
    find Interface type=dpdk 2>/dev/null) || return 1
  printf '%s\n' "$rows" | tr -d '"' | grep -E '^[^,]+,[0-9]+$' | sort -t, -k2,2nr -k1,1
  return 0
}

# The element size of PORT's pool; nothing when the query fails or has no such line.
pool_elements() {
  ovs-appctl --timeout=5 netdev-doca/get-mempool-info "$1" 2>/dev/null |
    sed -n 's/^[[:space:]]*elt_size=\([0-9][0-9]*\)[[:space:]]*$/\1/p' | head -n 1
}

# scan PORTS: verdict is "small" (a pool cannot hold a port's MTU), "ok" (every pool read is large enough) or
# "unknown" (no pool could be read); finding says which port, complete whether every port's pool was read.
scan() {
  local name mtu elements need seen=0 failed=0
  verdict=unknown finding="" complete=yes
  while IFS=, read -r name mtu; do
    [[ -n $name ]] || continue
    elements=$(pool_elements "$name")
    if [[ -z $elements ]]; then
      complete=no
      # An unavailable query fails for every port: stop asking.
      ((++failed >= 3 && seen == 0)) && break
      continue
    fi
    seen=$((seen + 1))
    need=$(needed "$mtu")
    if ((elements < need)); then
      verdict=small
      finding="$name has MTU $mtu, which needs $need-byte pool elements, and its pool has $elements-byte ones"
      return 0
    fi
    [[ -n $finding ]] || finding="$elements-byte pool elements hold the largest MTU, $mtu on $name"
  done <<<"$1"
  ((seen > 0)) && verdict=ok
  return 0
}

mkdir -p "$state" 2>/dev/null || exit 0

# Nothing to judge while OVS is down, starting or stopped on purpose.
systemctl is-active --quiet "$unit" 2>/dev/null || { rm -f "$state/small-since"; exit 0; }
offload=$(ovs-vsctl --timeout=5 get Open_vSwitch . other_config:hw-offload 2>/dev/null) ||
  { rm -f "$state/small-since"; exit 0; }
if [[ ${offload//\"/} != false ]]; then
  # With hardware offload the forwarded traffic does not use these buffers, and this site did not choose the setting.
  rm -f "$state/small-since"
  exit 0
fi
ports=$(doca_ports) || { rm -f "$state/small-since"; exit 0; }
[[ -n $ports ]] || { rm -f "$state/small-since"; exit 0; }
pid=$(systemctl show -p MainPID --value "$unit" 2>/dev/null) || pid=""
# One line for this ovs-vswitchd process and its ports: a judged state is not read again until either changes.
key="pid ${pid:-0} ports $(printf '%s' "$ports" | tr '\n' ' ')"
[[ -e $state/ok && $(<"$state/ok") == "$key" ]] && exit 0

scan "$ports"
case $verdict in
  unknown)
    rm -f "$state/small-since"
    say_once unknown notice "the pool of the DOCA ports cannot be read (ovs-appctl netdev-doca/get-mempool-info); nothing is checked or restarted"
    exit 0
    ;;
  ok)
    if [[ -e $state/small-since ]]; then
      say notice "the pool became large enough without a restart: $finding"
      rm -f "$state/small-since"
    fi
    if [[ $complete == yes ]]; then
      printf '%s\n' "$key" >"$state/ok"
      say_once ok-process info "ovs-vswitchd ${pid:-0}: $finding"
    fi
    exit 0
    ;;
esac

restarts=$(cat "$state/restarts" 2>/dev/null) || restarts=0
[[ $restarts =~ ^[0-9]+$ ]] || restarts=$max_restarts
if ((restarts >= max_restarts)); then
  say_once gave-up err "GAVE UP: $finding after $restarts restart(s) of ovs-vswitchd since boot; not restarting it again"
  exit 0
fi
now=$(date +%s)
since="" seen_pid=""
[[ -s $state/small-since ]] && read -r since seen_pid <"$state/small-since"
if [[ ! $since =~ ^[0-9]+$ || $seen_pid != "${pid:-0}" ]]; then
  printf '%s %s\n' "$now" "${pid:-0}" >"$state/small-since"
  say notice "pool too small: $finding (ovs-vswitchd ${pid:-0}); restart in ${grace}s if it stays so"
  exit 0
fi
((now - since >= grace)) || exit 0
last=$(cat "$state/last-restart" 2>/dev/null) || last=""
if [[ $last =~ ^[0-9]+$ ]] && ((now - last < backoff)); then
  say_once backoff notice "pool still too small after restart $restarts: $finding; next restart no sooner than ${backoff}s after the last"
  exit 0
fi

# Count the restart before it happens, so that a run cut short here cannot repeat it without bound.
restarts=$((restarts + 1))
printf '%s\n' "$restarts" >"$state/restarts" || exit 0
printf '%s\n' "$now" >"$state/last-restart" || exit 0
rm -f "$state/small-since" "$state/backoff"
say warning "HEAL: $finding for $((now - since))s (ovs-vswitchd ${pid:-0}): systemctl restart $unit (restart $restarts of $max_restarts since boot)"
if ! systemctl restart "$unit" >/dev/null 2>&1; then
  say err "HEAL FAILED: systemctl restart $unit failed"
  exit 1
fi

verdict=unknown
for ((waited = 0; waited < settle; waited += 5)); do
  sleep 5
  systemctl is-active --quiet "$unit" 2>/dev/null || continue
  ports=$(doca_ports) || continue
  [[ -n $ports ]] || continue
  scan "$ports"
  if [[ $verdict == ok ]]; then
    say warning "HEALED: ovs-vswitchd $(systemctl show -p MainPID --value "$unit" 2>/dev/null): $finding (restart $restarts since boot)"
    exit 0
  fi
done
if [[ $verdict == small ]]; then
  say err "HEAL FAILED: $finding ${settle}s after the restart"
  exit 1
fi
say notice "ovs-vswitchd restarted; its pool could not be read within ${settle}s, the next run checks it"
exit 0
