#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

dpf_buildx_retryable() {
  local failure
  # Inspect the final BuildKit error, not warnings or output from a RUN step.
  failure=$(awk '/^[Ee][Rr][Rr][Oo][Rr]:/ { failure=$0 } END { print failure }' "$1")
  [[ -n $failure ]] || return 1
  if printf '%s\n' "$failure" | grep -Eiq 'unauthorized|authentication required|insufficient_scope|access denied|requested access.*denied|(HTTP(/[0-9.]+)?|status( code)?)[ :]+(401|403)([^0-9]|$)|403 Forbidden|process .*did not complete successfully|dockerfile parse error'; then
    return 1
  fi
  printf '%s\n' "$failure" | grep -Eiq 'failed to (fetch (oauth|anonymous) token|authorize|resolve (source metadata|reference)|copy|push|do request)|unexpected status( code)? from (HEAD|GET|POST|PUT|PATCH)' || return 1
  printf '%s\n' "$failure" | grep -Eiq 'unexpected EOF|connection (reset by peer|refused|timed out)|i/o timeout|TLS handshake timeout|context deadline exceeded|Client.Timeout exceeded|timeout awaiting response headers|(HTTP(/[0-9.]+)?|status( code)?)[ :]+(429|5[0-9]{2})([^0-9]|$)|429 Too Many Requests|500 Internal Server Error|502 Bad Gateway|503 Service Unavailable|504 Gateway Timeout|toomanyrequests'
}

dpf_buildx_build() {
  local image=$1
  shift
  local attempt delay status
  local -a pipeline_status
  local attempt_log=${dpf_work}/buildx-attempt.log
  for attempt in 1 2 3; do
    printf 'DPF image %s: build attempt %s/3\n' "$image" "$attempt" >&2
    if docker buildx build --progress plain "$@" 2>&1 | tee "$attempt_log"; then
      return 0
    else
      pipeline_status=("${PIPESTATUS[@]}")
    fi
    status=${pipeline_status[0]}
    if (( pipeline_status[1] != 0 )); then
      return "${pipeline_status[1]}"
    fi
    printf 'DPF image %s: build attempt %s/3 failed (exit %s)\n' "$image" "$attempt" "$status" >&2
    if (( attempt == 3 || status >= 128 )) || ! dpf_buildx_retryable "$attempt_log"; then
      return "$status"
    fi
    delay=5
    [[ $attempt != 2 ]] || delay=15
    printf 'DPF image %s: transient registry failure; retrying in %s seconds\n' "$image" "$delay" >&2
    sleep "$delay" || return "$?"
  done
}
