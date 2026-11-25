#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
status=0
hosts=(csc-host dhs-host dh-host dh2-host dh3-host)
for guest in "${hosts[@]}"; do
  # Blank hosts (DANTE topology) run no OS until NICo installs one.
  if [[ $("$vm" inspect "$guest" | python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])') == \
      nico-local/blank-host ]]; then
    echo "SKIP ssh-auth $guest (blank host behind its DPU)"
    continue
  fi
  if "$vm" shell "$guest" -- sh -c \
    'hostname; uname -m; systemctl is-active ssh; sudo -n true' >/dev/null 2>&1; then
    echo "PASS ssh-auth $guest"
  else
    echo "FAIL ssh-auth $guest"
    status=1
  fi
done
exit "$status"
