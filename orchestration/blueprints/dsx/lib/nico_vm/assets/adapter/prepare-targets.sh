#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# DPF must supply the first-boot seed. Only operate on unenrolled blank targets.
set -euo pipefail
vm=("${VM_BIN:?}" --state-dir "${VM_STATE_DIR:?}")
for number in "$@"; do
  [[ $number =~ ^[123]$ ]] || exit 2
  guest=nico-local-dpf-dpu-$number
  info=$("${vm[@]}" inspect "$guest")
  jq -e '.image | split(":")[0] == "nico-local-dpf/dpu-target"' <<<"$info" >/dev/null || {
    echo "Refusing to detach media from an unexpected image on $guest" >&2
    exit 1
  }
  if jq -e '(.config_drive_path // "") != ""' <<<"$info" >/dev/null; then
    if jq -e '.state == "running"' <<<"$info" >/dev/null; then
      "${vm[@]}" kill "$guest"
    fi
    for attempt in {1..10}; do
      "${vm[@]}" machine detach-config-drive "$guest" && break
      (( attempt < 10 )) || exit 1
      sleep 2
    done
  fi
  if ! "${vm[@]}" inspect "$guest" | jq -e '.state == "running"' >/dev/null; then
    "${vm[@]}" start "$guest" || echo "Checking whether board power started $guest" >&2
  fi
  "${vm[@]}" inspect "$guest" | jq -e '.state == "running" and (.config_drive_path // "") == ""' >/dev/null
done
