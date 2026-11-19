#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# HBN's nl2doca on a DPF DPU, checked and healed (dsx-dpu-nl2doca-heal.timer).
#
# DOCA OVS 3.4.0040 can abort ("assertion l4 failed in netdev_doca_prep_hwol_packet", also with hw-offload=false) and
# systemd restarts it. nl2docad then exits on EPIPE and supervisord restarts HBN's /usr/bin/nl2doca-docker-start. That
# wrapper starts nl2docad, sleeps 5 s, then waits for `pidof nl2docad` with no timeout. When a second abort kills
# nl2docad inside the sleep, the wrapper waits forever: supervisord shows nl2doca RUNNING, /cumulus/nl2docad is a stale
# FUSE mount ("Transport endpoint is not connected"), and every NVUE apply fails, so NICo cannot configure the DPU.
#
# Each run probes the HBN container, the doca_hbn container with /cumulus. When nl2docad has no process, or its
# /cumulus/nl2docad mount does not answer, for DSX_NL2DOCA_HEAL_GRACE seconds (longer than a normal restart), it
# unmounts the stale mount and restarts nl2doca. Every heal goes to syslog at warning priority (failures at err) and
# to /var/log/dsx-nl2doca-heal.log.
set -uo pipefail
export PATH=$PATH:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

readonly tag=dsx-nl2doca-heal
readonly state=${DSX_NL2DOCA_HEAL_STATE:-/run/dsx-nl2doca-heal}
readonly logfile=${DSX_NL2DOCA_HEAL_LOG:-/var/log/dsx-nl2doca-heal.log}
readonly grace=${DSX_NL2DOCA_HEAL_GRACE:-60}
readonly settle=${DSX_NL2DOCA_HEAL_SETTLE:-60}

# say PRIORITY MESSAGE: syslog (the journal) and the heal log.
say() {
  logger -t "$tag" -p "daemon.$1" -- "$2" 2>/dev/null || true
  printf '%s %s %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$tag" "${1^^}" "$2" >>"$logfile" 2>/dev/null || true
  printf '%s: %s\n' "${1^^}" "$2" >&2
}

in_hbn() {
  ctr -n k8s.io task exec --exec-id "$tag-$$-$RANDOM" "$hbn" sh -c "$1" </dev/null
}

hbn_container() {
  local id
  for id in $(ctr -n k8s.io task ls 2>/dev/null | awk '$3 == "RUNNING" { print $1 }'); do
    ctr -n k8s.io container info "$id" 2>/dev/null | grep -q '"Image": "[^"]*doca_hbn' || continue
    # The HBN pod has several doca_hbn containers; nl2doca runs in the one with /cumulus.
    ctr -n k8s.io task exec --exec-id "$tag-$$-$RANDOM" "$id" test -d /cumulus </dev/null 2>/dev/null || continue
    printf '%s\n' "$id"
    return 0
  done
  return 1
}

# One line: "ok|dead|stale <supervisord state of nl2doca>".
probe() {
  in_hbn '
    if ! pidof nl2docad >/dev/null; then health=dead
    elif ! stat /cumulus/nl2docad/ctrl >/dev/null 2>&1; then health=stale
    else health=ok
    fi
    echo "$health $(supervisorctl status nl2doca 2>/dev/null | awk "{ print \$2 }")"' 2>/dev/null
}

mkdir -p "$state"
if ! hbn=$(hbn_container); then
  # No HBN yet (before DPF provisions the DPU, or during a reinstall): nothing to check.
  rm -f "$state/unhealthy-since"
  exit 0
fi
read -r health program < <(probe) || true
health=${health:-unknown} program=${program:-unknown}

if [[ $health == ok ]]; then
  if [[ -e $state/unhealthy-since ]]; then
    say notice "nl2doca recovered without a heal (container ${hbn:0:12})"
    rm -f "$state/unhealthy-since"
  fi
  exit 0
fi
if [[ $health == unknown || $program == STOPPED ]]; then
  # The probe failed (container stopping) or someone stopped nl2doca on purpose: leave it alone.
  rm -f "$state/unhealthy-since"
  exit 0
fi

now=$(date +%s)
if [[ ! -s $state/unhealthy-since ]]; then
  printf '%s\n' "$now" >"$state/unhealthy-since"
  say notice "nl2doca unhealthy: nl2docad $health, supervisord $program (container ${hbn:0:12}); heal in ${grace}s if it stays so"
  exit 0
fi
since=$(<"$state/unhealthy-since")
((now - since >= grace)) || exit 0

say warning "HEAL: nl2docad $health for $((now - since))s, supervisord nl2doca $program (container ${hbn:0:12}): umount -l /cumulus/nl2docad; supervisorctl restart nl2doca"
in_hbn 'umount -l /cumulus/nl2docad 2>/dev/null; supervisorctl restart nl2doca' >/dev/null 2>&1
rm -f "$state/unhealthy-since"
count=$(($(cat "$state/heals" 2>/dev/null || echo 0) + 1))
printf '%s\n' "$count" >"$state/heals"

for ((waited = 0; waited < settle; waited += 5)); do
  sleep 5
  read -r health program < <(probe) || true
  if [[ ${health:-} == ok ]]; then
    say warning "HEALED: nl2docad $(in_hbn 'pidof nl2docad' 2>/dev/null) up, /cumulus/nl2docad answers (heal $count since boot)"
    exit 0
  fi
done
say err "HEAL FAILED: nl2docad ${health:-unknown}, supervisord nl2doca ${program:-unknown} ${settle}s after the restart; next try in ${grace}s"
exit 1
