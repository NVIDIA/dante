#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Read-only helper for the site-secrets planner. MODE=kind prints what
# TARGET_DIR is: file, chart, kustomize, dir or missing. MODE=read prints the YAML
# manifests in TARGET_DIR as one multi-document stream; RECURSE=true descends.
set -euo pipefail
D=${TARGET_DIR:?}
case "${MODE:?}" in
  kind)
    if [ -f "$D" ]; then echo file
    elif [ ! -d "$D" ]; then echo missing
    elif [ -f "$D/Chart.yaml" ]; then echo chart
    elif [ -f "$D/kustomization.yaml" ] || [ -f "$D/kustomization.yml" ] || [ -f "$D/Kustomization" ]; then echo kustomize
    else echo dir
    fi ;;
  read)
    [ -d "$D" ] || { echo "not a directory: $D" >&2; exit 1; }
    depth=(-maxdepth 1)
    [ "${RECURSE:-false}" = true ] && depth=()
    find "$D" ${depth[@]+"${depth[@]}"} -type f \( -name '*.yaml' -o -name '*.yml' \) -print0 | sort -z |
      while IFS= read -r -d '' file; do printf '\n---\n'; cat "$file"; done ;;
  *) echo "unknown MODE" >&2; exit 2 ;;
esac
