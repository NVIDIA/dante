#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Helmfile selects this temporary wrapper through HELMFILE_HELM_BINARY.
# These commands resolve/download the chart before applying any release.
case ${1:-} in
  install|upgrade|pull|template) ;;
  *) exec "$DANTE_NICO_HELM_BINARY" "$@" ;;
esac

errors=$(mktemp "$DANTE_NICO_HELM_RETRY_DIR/stderr.XXXXXXXX")
trap 'rm -f -- "$errors"' EXIT
for ((attempt=1; attempt<=DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS; attempt++)); do
  if "$DANTE_NICO_HELM_BINARY" "$@" 2>"$errors"; then
    cat "$errors" >&2
    exit 0
  else
    status=$?
  fi
  cat "$errors" >&2
  # Match only Helm's bare HTTP chart-archive download error. In particular,
  # INSTALLATION/UPGRADE FAILED, hooks, API failures, 4xx authorization/not-found,
  # TLS validation, cancellation, and readiness timeouts must not replay a release.
  if [[ $status != 1 ]] ||
     [[ $(grep -c '^Error:' "$errors") != 1 ]] ||
     ! grep -Eq '^Error: failed to fetch https?://[^[:space:]]+[.]tgz([?][^[:space:]]*)? : (429|500|502|503|504)( [^[:cntrl:]]*)?$' "$errors"; then
    exit "$status"
  fi
  if ((attempt == DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS)); then
    printf 'NICo prerequisite chart download exhausted %s attempt(s)\n' "$attempt" >&2
    exit "$status"
  fi
  delay=$(awk -v base="$DANTE_NICO_HELM_DOWNLOAD_DELAY" -v attempt="$attempt" 'BEGIN { print base * attempt }')
  printf 'NICo prerequisite chart download failed (attempt %s/%s); retrying in %ss\n' \
    "$attempt" "$DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS" "$delay" >&2
  sleep "$delay"
done
