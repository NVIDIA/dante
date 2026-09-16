#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# NICo split its cloud-init routes by consumer. Retain compatibility with
# earlier control planes only when the DPU route is absent.
nico_machine_interface_id_from_pxe() (
  nico_userdata=$(mktemp)
  trap 'rm -f "$nico_userdata"' EXIT HUP INT TERM
  for nico_route in dpu/user-data user-data; do
    nico_status=$(curl --silent --show-error --retry 12 --retry-connrefused \
      --retry-delay 2 --connect-timeout 5 --max-time 30 \
      --output "$nico_userdata" --write-out '%{http_code}' \
      "${1%/}/api/v0/cloud-init/$nico_route") || return 1
    case "$nico_status" in
      200) nico_machine_interface_id_from_user_data <"$nico_userdata"; return $? ;;
      404) ;;
      *) echo "NICo DPU cloud-init request failed: HTTP $nico_status" >&2; return 1 ;;
    esac
  done
  echo 'NICo exposes neither the DPU nor legacy cloud-init endpoint' >&2
  return 1
)
