#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Hosts behind their DPUs boot a blank disk and get their OS from NICo, like DANTE's blank hosts.
# vmctl still attaches its config drive, which Scout would inventory as a disk; detach it. The DPF DPUs' blank targets
# get theirs from the stock BFB over RShim, whose cloud-init must read DPF's seed, not vmctl's config drive.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
# shellcheck source=dsx-parallel.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/dsx-parallel.sh"

# Each guest is stopped, changed and started by itself, so the guests are done in parallel.
detach() {
  local guest=$1 details image drive attempt state error
  details=$("$vm" inspect "$guest" 2>/dev/null) || return 0
  image=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])' <<<"$details")
  [[ $image == nico-local/blank-* ]] || return 0
  drive=$(python3 -c 'import json,sys; print(json.load(sys.stdin).get("config_drive_path") or "")' <<<"$details")
  if [[ -n $drive ]]; then
    # A blank disk has no OS to shut down gracefully.
    "$vm" kill "$guest" >/dev/null
    for attempt in {1..10}; do
      "$vm" machine detach-config-drive "$guest" >/dev/null && break
      ((attempt < 10)) || { echo "$guest: config drive could not be detached" >&2; return 1; }
      sleep 2
    done
    # Something else can start the guest again in the meantime (a DPU follows its BMC's board power). A start that
    # finds the guest running is not an error: the check below verifies that it runs without the drive.
    if ! error=$("$vm" start "$guest" 2>&1); then
      state=$("$vm" inspect "$guest" | python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])')
      [[ $state == running ]] || { printf '%s\n' "$error" >&2; echo "$guest: could not be started again" >&2; return 1; }
      echo "$guest was already running again"
    fi
  fi
  state=$("$vm" inspect "$guest" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["state"], bool(d.get("config_drive_path")))')
  [[ $state == 'running False' ]] || { echo "$guest: expected running without a config drive, got: $state" >&2; return 1; }
  echo "PASS $guest runs a blank disk without a config drive"
}

dsx_parallel detach csc-host dhs-host dh-host dh2-host dh3-host dhs-dpu dh-dpu dh2-dpu dh3-dpu
