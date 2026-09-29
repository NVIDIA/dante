// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	_ "embed"
	"strings"
)

//go:embed managed_cli.py
var managedCLIApprovalPython string

// CLIAdminPolicySupported validates the explicit deployment authority policy.
func CLIAdminPolicySupported(policy string) bool {
	return policy == "" || policy == "manual" || policy == "managed-local-cli"
}

// ManagedRestartScript adds opt-in native approval of the verified sandbox CLI.
// The caller supplies the sandbox execution function and environment arguments;
// its internal SSH client remains responsible for execution and dry-run support.
var ManagedRestartScript = `
gateway_managed_local_cli_restart() {
  local output status request_id
  if output="$("$@" openclaw gateway restart --safe --skip-deferral --json 2>&1)"; then
    printf '%s\n' "$output"
    return 0
  else
    status=$?
  fi
  case "$output" in
    *"scope upgrade pending approval"*) ;;
    *) printf '%s\n' "$output" >&2; return "$status" ;;
  esac
  request_id="$(printf '%s' "$output" | python3 -c 'import re,sys
ids = set(re.findall(r"scope upgrade pending approval \(requestId: ([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})\)", sys.stdin.read()))
if len(ids) != 1:
    sys.exit(1)
print(next(iter(ids)))')" || { echo 'Missing or ambiguous native scope-upgrade request ID' >&2; return 1; }
  # Do not print devices list/approve output: native responses can contain tokens.
  "$@" python3 -c '` + strings.ReplaceAll(managedCLIApprovalPython, "'", "'\"'\"'") + `' "$request_id" || return 1
  "$@" openclaw gateway restart --safe --skip-deferral --json
}
gateway_restart_with_cli_policy() {
  local policy="$1" timeout="$2"
  shift 2
  case "$policy" in
    manual|'') gateway_restart_with_approval_wait "$timeout" "$@" openclaw gateway restart --safe --skip-deferral --json ;;
    managed-local-cli) gateway_restart_with_approval_wait "$timeout" gateway_managed_local_cli_restart "$@" ;;
    *) echo 'Invalid OpenClaw CLI admin policy' >&2; return 2 ;;
  esac
}
`
