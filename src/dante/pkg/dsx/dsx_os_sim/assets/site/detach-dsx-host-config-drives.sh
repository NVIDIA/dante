#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Hosts behind their DPUs boot a blank disk and get their OS from NICo, like DANTE's blank hosts.
# vmctl still attaches its config drive, which Scout would inventory as a disk; detach it. The DPF DPUs' blank targets
# get theirs from the stock BFB over RShim, whose cloud-init must read DPF's seed, not vmctl's config drive.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm

hosts=(csc-host dhs-host dh-host dh2-host dh3-host dhs-dpu dh-dpu dh2-dpu dh3-dpu)
for guest in "${hosts[@]}"; do
  details=$("$vm" inspect "$guest" 2>/dev/null) || continue
  image=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])' <<<"$details")
  [[ $image == nico-local/blank-* ]] || continue
  drive=$(python3 -c 'import json,sys; print(json.load(sys.stdin).get("config_drive_path") or "")' <<<"$details")
  if [[ -n $drive ]]; then
    # A blank disk has no OS to shut down gracefully.
    "$vm" kill "$guest" >/dev/null
    for attempt in {1..10}; do
      "$vm" machine detach-config-drive "$guest" >/dev/null && break
      ((attempt < 10)) || { echo "$guest: config drive could not be detached" >&2; exit 1; }
      sleep 2
    done
    "$vm" start "$guest" >/dev/null
  fi
  state=$("$vm" inspect "$guest" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["state"], bool(d.get("config_drive_path")))')
  [[ $state == 'running False' ]] || { echo "$guest: expected running without a config drive, got: $state" >&2; exit 1; }
  echo "PASS $guest runs a blank disk without a config drive"
done
