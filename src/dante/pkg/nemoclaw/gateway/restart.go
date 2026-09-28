// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package gateway supplies native gateway lifecycle scripts. The calling SSH
// client owns command execution and dry-run behavior.
package gateway

// RestartScript retries only an explicit pending scope-upgrade response. It
// never approves a device or changes authentication settings.
const RestartScript = `
gateway_restart_with_approval_wait() {
  local approval_timeout="$1" output status deadline now delay last_output=""
  shift
  case "$approval_timeout" in
    ''|*[!0-9]*) echo "Invalid OpenClaw restart approval timeout" >&2; return 2 ;;
  esac
  if [ "$approval_timeout" -gt 300 ]; then
    echo "OpenClaw restart approval timeout must be between 0 and 300 seconds" >&2
    return 2
  fi
  deadline=$(( $(date +%s) + approval_timeout ))
  while true; do
    if output="$("$@" 2>&1)"; then
      printf '%s\n' "$output"
      return 0
    else
      status=$?
    fi
    if [ "$output" != "$last_output" ]; then
      printf '%s\n' "$output" >&2
      last_output="$output"
    fi
    case "$output" in
      *"scope upgrade pending approval"*) ;;
      *) return "$status" ;;
    esac
    now=$(date +%s)
    if [ "$now" -ge "$deadline" ]; then
      echo "OpenClaw restart is still awaiting operator approval; approval wait expired (${approval_timeout}s)" >&2
      return "$status"
    fi
    echo "OpenClaw restart awaits explicit operator review of the requestId above; approve only the verified local CLI request. Retrying in at most 5 seconds." >&2
    delay=$(( deadline - now ))
    if [ "$delay" -gt 5 ]; then delay=5; fi
    sleep "$delay"
  done
}
`
