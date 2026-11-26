#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

manifest=${1:?rack manifest path is required}
rack_index=${2:?rack index is required}

seed_one() {
  local address=$1 revision
  revision=$(curl -skSf -u admin:admin -X POST -H 'content-type: application/json' \
    -d '{}' "https://${address}/nvue_v1/revision" | jq -er '.id')
  curl -skSf -u admin:admin -X PATCH -H 'content-type: application/json' \
    -d '{"role":"admin","password":"bnZvcy1wYXNzd29yZA=="}' \
    "https://${address}/nvue_v1/system/aaa/user/nvosadmin?rev=${revision}" >/dev/null
  curl -skSf -u admin:admin -X PATCH -H 'content-type: application/json' \
    -d '{"state":"apply"}' "https://${address}/nvue_v1/revision/${revision}" >/dev/null
  curl -skSf -u nvosadmin:nvos-password -X PATCH -H 'content-type: application/json' \
    -d '{"state":"save"}' "https://${address}/nvue_v1/revision/applied" >/dev/null
}

export -f seed_one
jq -er --argjson index "$rack_index" '.racks[$index - 1].switch_ips[]' "$manifest" \
  | xargs -P 9 -n 1 bash -c 'seed_one "$1"' _
