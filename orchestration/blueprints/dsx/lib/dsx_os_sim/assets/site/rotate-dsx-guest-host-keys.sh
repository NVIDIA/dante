#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Trust each guest's own SSH host key under its machine ID, in place of the image keys that the first boot trusted.
# A guest with a key from its config drive (start-dsx-site-stacks.sh) already has it: its entry comes from the key
# file, and the SSH check at the end verifies that the guest presents it. Any other guest makes a new key here.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly state_dir=${DSX_VMCTL_STATE_DIR:?DSX_VMCTL_STATE_DIR is required}
readonly known_hosts="$state_dir/ssh/identity.known_hosts"
readonly host_key_dir="$state_dir/ssh/guest-host-keys"
# stock_dpu_bmc.units: these units' DPU BMCs run stock BlueField-3 BMC firmware. It has its own host key, and vm shell
# does not reach it, so there is no key to rotate or to trust here.
# The setting, or what the deploy recorded when a hook calls this script by itself (stock-dpu-bmc-units.sh).
# shellcheck source=stock-dpu-bmc-units.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/stock-dpu-bmc-units.sh"
# shellcheck source=dsx-parallel.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/dsx-parallel.sh"
readonly stock_units=" ${DSX_SITE_STOCK_DPU_BMC_UNITS:-} "
stock_bmc() { [[ $1 == *-dpu-bmc && $stock_units == *" ${1%-dpu-bmc} "* ]]; }
guests=()
candidates=(
  csc-host csc-dpu csc-host-bmc csc-dpu-bmc
  dhs-host dhs-dpu dhs-host-bmc dhs-dpu-bmc
  dh-host dh-dpu dh-host-bmc dh-dpu-bmc
  dh2-host dh2-dpu dh2-host-bmc dh2-dpu-bmc
  dh3-host dh3-dpu dh3-host-bmc dh3-dpu-bmc
  site-router
)
for guest in "${candidates[@]}"; do
  stock_bmc "$guest" && continue
  image=$("$vm" inspect "$guest" 2>/dev/null |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])' 2>/dev/null) || continue
  # Blank hosts (DANTE topology) run no OS until NICo installs one; blank DPF DPUs none until DPF installs the stock
  # BFB, which brings its own host keys.
  [[ $image == nico-local/blank-* ]] || guests+=("$guest")
done
readonly guests
# DSX_SITE_ROLES limits a rerun to some units (e.g. "dhs" after recreating it); "site" is the fabric router.
readonly all_roles=" csc dhs dh dh2 dh3 site "
readonly roles=" ${DSX_SITE_ROLES:-csc dhs dh dh2 dh3 site} "
selected() { [[ $roles == *" ${1%%-*} "* ]]; }

wait_for_shell() {
  local guest=$1 attempt
  for attempt in {1..10}; do
    if timeout --kill-after=2s 15s "$vm" shell "$guest" -- true; then
      return 0
    fi
    printf 'waiting for stable SSH to %s (%d/10)\n' "$guest" "$attempt" >&2
    sleep 2
  done
  printf 'SSH to %s did not stabilize\n' "$guest" >&2
  return 1
}

selected_guests=()
for guest in "${guests[@]}"; do
  if selected "$guest"; then
    selected_guests+=("$guest")
  fi
done
readonly selected_guests

# Each guest's new known_hosts line goes to a file of its own, so that the guests can be done in parallel; the
# known_hosts file is then written from these files in the fixed order of the guests. A guest that makes a new key
# here also writes the file GUEST.new-key, so that the script waits for its sshd restart.
rotate() {
  local guest=$1 machine_id preboot public_key
  # The machine ID, and whether the machine got its own key on its config drive.
  read -r machine_id preboot < <(
    "$vm" inspect "$guest" | python3 -c \
      'import json, sys; m = json.load(sys.stdin); print(m["id"], "DSX_GUEST_HOST_KEY" in (m.get("env") or {}))'
  )
  [[ $preboot != True || -f $host_key_dir/$guest.pub ]] || {
    echo "$guest got a host key on its config drive, but $host_key_dir/$guest.pub is missing" >&2
    return 1
  }
  [[ $preboot == True ]] || wait_for_shell "$guest"
  [[ $machine_id =~ ^[0-9a-f-]{36}$ ]] || {
    echo "invalid machine ID returned by $guest: $machine_id" >&2
    return 1
  }
  if [[ $preboot == True ]]; then
    public_key=$(cut -d' ' -f1-2 "$host_key_dir/$guest.pub")
  else
    public_key=$("$vm" shell "$guest" -- sudo sh -c '
      set -eu
      rm -f /etc/ssh/ssh_host_*
      ssh-keygen -q -t ed25519 -N "" -f /etc/ssh/ssh_host_ed25519_key
      cat /etc/ssh/ssh_host_ed25519_key.pub
      systemd-run --quiet --on-active=2s systemctl restart ssh.service
    ')
    : >"$rotated/$guest.new-key"
  fi
  [[ $public_key == ssh-ed25519\ * ]] || {
    echo "invalid SSH host key returned by $guest" >&2
    return 1
  }
  printf 'vm-%s %s\n' "$machine_id" "$public_key" >"$rotated/$guest.part"
  mv -f -- "$rotated/$guest.part" "$rotated/$guest"
  if [[ $preboot == True ]]; then
    echo "host key from its config drive"
  else
    echo "new host key"
  fi
}

# publish_rotated: when the rotation stops before its end (a failed guest, a signal), the guests that rotated may have
# their new keys already, and vm shell reaches them only with those keys. Trust the new keys of the guests that
# rotated and keep every other entry of known_hosts. known_hosts changes only when the new file is complete. The trap
# runs this where bash ignores errexit, so every step is checked.
publish_rotated() {
  local guest
  local -a done_guests=()
  for guest in "${selected_guests[@]}"; do
    if [[ -s $rotated/$guest ]]; then
      done_guests+=("$guest")
    fi
  done
  if ((${#done_guests[@]} > 0)); then
    : >"$pending.ids" || return 1
    for guest in "${done_guests[@]}"; do
      awk '{ print $1 " " }' "$rotated/$guest" >>"$pending.ids" || return 1
    done
    : >"$pending" || return 1
    if [[ -f $known_hosts ]]; then
      # grep exits 1 when it selects no line, 2 on an error.
      grep -v -F -f "$pending.ids" "$known_hosts" >>"$pending"
      (($? <= 1)) || return 1
    fi
    for guest in "${done_guests[@]}"; do
      cat -- "$rotated/$guest" >>"$pending" || return 1
    done
    mv -f -- "$pending" "$known_hosts" || return 1
  fi
  echo "the host key rotation did not finish; known_hosts trusts the new keys of: ${done_guests[*]:-no guest}" >&2
}

# finish: on any exit before known_hosts has every new key, publish the keys of the guests that rotated; then remove
# the work files. When that fails, the new keys stay in their files for a person to trust by hand.
published=false
finish() {
  rm -f -- "$pending.ids"
  if [[ $published != true ]] && ! publish_rotated; then
    echo "could not write known_hosts; the new keys of the guests that rotated are in $rotated" >&2
    rm -f -- "$pending" "$pending.ids"
    return
  fi
  rm -f -- "$pending" "$pending.ids"
  rm -rf -- "$rotated"
}

pending=$(mktemp "$state_dir/ssh/.known-hosts.XXXXXX")
rotated=$(mktemp -d "$state_dir/ssh/.rotated.XXXXXX")
trap finish EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
chmod 0600 "$pending"
if [[ $roles != "$all_roles" && -f $known_hosts ]]; then
  # Keep the other units' per-guest entries; the selected guests get new ones below.
  # Drop the baked-image wildcards so no shared image key stays trusted.
  for guest in "${selected_guests[@]}"; do
    "$vm" inspect "$guest" | python3 -c 'import json, sys; print("vm-" + json.load(sys.stdin)["id"] + " ")'
  done >"$pending.ids"
  grep -v -F -f "$pending.ids" "$known_hosts" | awk '$1 ~ /^vm-[0-9a-f-]+$/' >"$pending" || true
  rm -f -- "$pending.ids"
fi

echo "rotating the SSH host keys of ${#selected_guests[@]} guests: ${selected_guests[*]}"
dsx_parallel rotate "${selected_guests[@]}"
for guest in "${selected_guests[@]}"; do
  cat -- "$rotated/$guest"
done >>"$pending"
mv -f -- "$pending" "$known_hosts"
published=true
echo "trusted the new host keys of ${#selected_guests[@]} guests"
# A guest that made a new key restarts sshd 2 s after it wrote the key.
for guest in "${selected_guests[@]}"; do
  if [[ -e $rotated/$guest.new-key ]]; then
    sleep 4
    break
  fi
done
dsx_parallel wait_for_shell "${selected_guests[@]}"
echo "every rotated guest answers SSH with its new host key"
