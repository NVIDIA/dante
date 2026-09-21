#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Helmfile selects this temporary wrapper through HELMFILE_HELM_BINARY.
# These commands resolve/download the chart before applying any release.
case ${1:-} in
  install|upgrade|pull|template) ;;
  repo)
    # Adding a repository only fetches its index and updates the local cache.
    # Retrying this read must not restart setup or replay earlier releases.
    [[ ${2:-} == add ]] || exec "$DANTE_NICO_HELM_BINARY" "$@"
    ;;
  *) exec "$DANTE_NICO_HELM_BINARY" "$@" ;;
esac

# The chart's legacy registry contains only amd64 for the pinned operator.
# Its upstream GHCR repository publishes the same tags for both architectures.
# Keep the chart-selected version and scope the override to this prerequisite.
case $(uname -m) in
  aarch64|arm64)
    if [[ ${1:-} == install || ${1:-} == upgrade || ${1:-} == template ]]; then
      for argument in "$@"; do
        if [[ $argument == postgres-operator/postgres-operator ]]; then
          set -- "$@" --set-string image.registry=ghcr.io --set-string image.repository=zalando/postgres-operator
          break
        fi
      done
    fi
    ;;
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
  retryable=false
  if [[ ${1:-} == repo ]]; then
    if grep -Eq '^Error: looks like "https?://[^[:space:]]+" is not a valid chart repository or cannot be reached: Get "https?://[^[:space:]]+/index[.]yaml": .*([Cc]lient[.]Timeout|context deadline exceeded|i/o timeout|server misbehaving|temporary failure in name resolution|connection reset by peer)' "$errors"; then
      retryable=true
    fi
  elif grep -Eq '^Error: failed to fetch https?://[^[:space:]]+[.]tgz([?][^[:space:]]*)? : (429|500|502|503|504)( [^[:cntrl:]]*)?$' "$errors"; then
    retryable=true
  fi
  if [[ $status != 1 ]] ||
     [[ $(grep -c '^Error:' "$errors") != 1 ]] ||
     [[ $retryable != true ]]; then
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
