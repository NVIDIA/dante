#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

case "${NICO_MACHINE_CREATION_ENABLED:-}" in
  true|false) ;;
  *) echo "NICO_MACHINE_CREATION_ENABLED must be true or false" >&2; exit 2 ;;
esac
kubectl=${KUBECTL_BIN:-kubectl}

"$kubectl" get configmap nico-api-site-config-files -n nico-system -o json |
  jq --arg enabled "$NICO_MACHINE_CREATION_ENABLED" '
    def set_creation:
      (if endswith("\n") then . else . + "\n" end) |
      if test("(?m)^[ \\t]*\\[site_explorer\\][ \\t]*(#.*)?$") then
        sub("(?ms)^(?<header>[ \\t]*\\[site_explorer\\][^\\n]*\\n)(?<body>.*?)(?=^[ \\t]*\\[|\\z)";
          .header +
          (if (.body | test("(?m)^[ \\t]*create_machines[ \\t]*=")) then
            (.body | gsub("(?m)^[ \\t]*create_machines[ \\t]*=.*$"; "create_machines = " + $enabled))
          else "create_machines = " + $enabled + "\n" + .body end))
      else rtrimstr("\n") + "\n\n[site_explorer]\ncreate_machines = " + $enabled + "\n" end;
    if any(.data | keys[]; endswith("site-config.toml")) then
      .data |= with_entries(if (.key | endswith("site-config.toml")) then .value |= set_creation else . end)
    else error("NICo site ConfigMap has no site-config.toml data") end
  ' | "$kubectl" apply -f - >/dev/null

echo "Persisted NICo Site Explorer machine creation: $NICO_MACHINE_CREATION_ENABLED"
