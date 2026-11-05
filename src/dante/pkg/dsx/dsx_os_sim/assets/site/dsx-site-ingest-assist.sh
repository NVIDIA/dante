#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Stand-ins for what real hardware and the fabric do during a DSX ingest. Runs on the outer host as the
# operator's user service (dsx-site-ingest-assist.service):
# - When NICo HTTP-boots a DPU into its OS installer, restart the DPU into its preinstalled OS: NICo's 1.8 GB
#   installer initrd does not fit the simulated DPU. A provisioned DPU's boot script instead exits into the OS.
#   Then install NICo's DPU software from that NICo (dsx-dpu-software.sh), as its BFB install does on a real DPU.
# - When a DPU's shim reports NICo's admin L2 VNI, stitch it into the area's admin network on the fabric
#   router (DANTE's configure-admin-fabric.sh), so the host behind the DPU reaches NICo.
# - Keep each DPU's shim startable after a hard power cycle: the shim saves its NICo projection without an atomic
#   write, so NICo's platform power cycle can leave it empty, and the shim then refuses to start.
set -uo pipefail

readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}
readonly stitch=${DSX_STITCH_ADMIN_VNI:-${DSX_SITE_OPERATOR_HOME:-$HOME}/stitch-dsx-admin-vni.sh}
readonly dpu_software=${DSX_DPU_SOFTWARE:-${DSX_SITE_OPERATOR_HOME:-$HOME}/dsx-dpu-software.sh}
readonly run_dir=/run/user/$UID/vm
# The DHS and data hall DPUs are DPF's; nothing here applies to them, and bring-up does not install the service.
readonly dpus=()
readonly installer_grace=15
# Pending and running DPU software installs, kept on disk so an install interrupted by a restart resumes.
readonly state_dir=${XDG_STATE_HOME:-$HOME/.local/state}/dsx-site-ingest-assist
declare -A ids handled_boots pending_since stitched guarded
declare -A software_pid
last_stitch_poll=-60

machine_id() {
  "$vm" inspect "$1" </dev/null 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' 2>/dev/null
}

# A new NICo boot script without "exit into the OS" is the installer: restart once it has had time to print.
# vmctl starts a new run directory, with its own serial log, at each restart, so count across all of the machine's
# serial logs: the installer boot may already sit in an older one when it is first seen.
check_installer_boot() {
  local dpu=$1 id boots exits key
  local -a serials
  id=${ids[$dpu]}
  serials=("$run_dir/$id"/*/serial.log)
  [[ -e ${serials[0]} ]] || return 0
  boots=$(cat -- "${serials[@]}" 2>/dev/null | grep -ac '/api/v0/pxe/boot\.\.\. ok')
  exits=$(cat -- "${serials[@]}" 2>/dev/null | grep -ac 'exit into the OS')
  key="$id|$boots"
  ((boots > 0)) && [[ -z ${handled_boots[$key]:-} ]] || return 0
  if ((exits >= boots)); then
    handled_boots[$key]=1
    unset 'pending_since[$key]'
  elif [[ -z ${pending_since[$key]:-} ]]; then
    pending_since[$key]=$SECONDS
  elif ((SECONDS - pending_since[$key] >= installer_grace)); then
    echo "$dpu: NICo booted its OS installer; restarting into the preinstalled OS"
    if "$vm" restart --force "$dpu" </dev/null >/dev/null 2>&1; then
      handled_boots[$key]=1
      unset 'pending_since[$key]'
      touch "$state_dir/$dpu.pending"
    else
      echo "$dpu: restart failed; retrying"
    fi
  fi
}

# Once a DPU restarted out of NICo's installer is up, install NICo's DPU software in the background, so the other
# checks keep running.
check_dpu_software() {
  local dpu=$1 pid=${software_pid[$1]:-}
  if [[ -n $pid ]]; then
    kill -0 "$pid" 2>/dev/null && return 0
    unset 'software_pid[$dpu]'
    wait "$pid" || echo "$dpu: NICo DPU software install failed; run ~/dsx-dpu-software.sh $dpu by hand"
    rm -f -- "$state_dir/$dpu.installing"
    return 0
  fi
  [[ -e $state_dir/$dpu.pending ]] || return 0
  timeout 10 "$vm" shell "$dpu" -- true </dev/null >/dev/null 2>&1 || return 0
  mv -f -- "$state_dir/$dpu.pending" "$state_dir/$dpu.installing"
  echo "$dpu: installing NICo's DPU software"
  (
    "$dpu_software" "$dpu" </dev/null 2>&1 | LC_ALL=C sed -u -e 's/[^[:print:]\t]//g' -e "s/^/$dpu: /"
    exit "${PIPESTATUS[0]}"
  ) &
  software_pid[$dpu]=$!
}

# The shim's projection names the admin network as a VNI without a VRF.
check_admin_vni() {
  local dpu=$1 vni
  vni=$(timeout 30 "$vm" shell "$dpu" -- sudo cat /var/lib/nico-hardware-shim/state.json </dev/null 2>/dev/null |
    python3 -c '
import json, sys
projection = json.load(sys.stdin) or {}
vni = projection.get("vni")
if not projection.get("vrf") and isinstance(vni, int) and 0 < vni <= 16777215:
    print(vni)' 2>/dev/null) || return 0
  [[ -n $vni && ${stitched[$dpu]:-} != "$vni" ]] || return 0
  if "$stitch" "$dpu" </dev/null >/dev/null 2>&1; then
    stitched[$dpu]=$vni
    echo "$dpu: stitched admin VNI $vni into its area's admin network"
  else
    echo "$dpu: stitching admin VNI $vni failed"
  fi
}

# A systemd drop-in survives the DPU kit replacing the shim's unit file.
guard_shim_state() {
  local dpu=$1
  timeout 30 "$vm" shell "$dpu" -- sudo sh -c '
    set -eu
    dir=/etc/systemd/system/nico-hardware-shim.service.d
    [ -f "$dir/10-dsx-empty-projection.conf" ] && exit 0
    mkdir -p "$dir"
    printf "%s\n" "[Service]" "ExecStartPre=/bin/sh -c \"[ -s /var/lib/nico-hardware-shim/state.json ] || rm -f /var/lib/nico-hardware-shim/state.json\"" \
      >"$dir/10-dsx-empty-projection.conf"
    systemctl daemon-reload' </dev/null >/dev/null 2>&1 || return 0
  guarded[$dpu]=1
  echo "$dpu: shim guarded against an empty projection"
}

# A unit recreated in place (DSX_SITE_ROLES rerun) gets a new machine ID: forget what was known about the old one.
forget_recreated() {
  local machine=$1
  [[ -n ${ids[$machine]:-} && ! -d $run_dir/${ids[$machine]} ]] || return 0
  unset 'ids[$machine]' 'guarded[$machine]' 'stitched[$machine]'
  rm -f -- "$state_dir/$machine.pending"
}

mkdir -p -- "$state_dir"
for interrupted in "$state_dir"/*.installing; do
  [[ -e $interrupted ]] && mv -f -- "$interrupted" "${interrupted%.installing}.pending"
done

while true; do
  for machine in "${dpus[@]}"; do
    forget_recreated "$machine"
  done
  for dpu in "${dpus[@]}"; do
    [[ -n ${ids[$dpu]:-} ]] || ids[$dpu]=$(machine_id "$dpu")
    [[ -n ${ids[$dpu]} ]] || continue
    check_installer_boot "$dpu"
    check_dpu_software "$dpu"
    [[ -n ${guarded[$dpu]:-} ]] || guard_shim_state "$dpu"
  done
  if ((SECONDS - last_stitch_poll >= 20)); then
    last_stitch_poll=$SECONDS
    for dpu in "${dpus[@]}"; do
      [[ -n ${ids[$dpu]:-} ]] && check_admin_vni "$dpu"
    done
  fi
  sleep 3
done
