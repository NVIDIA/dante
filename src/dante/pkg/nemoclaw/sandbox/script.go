// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package sandbox provides remote sandbox discovery helpers. The calling SSH
// client owns command execution and dry-run behavior.
package sandbox

// LookupScript resolves one running sandbox in the default OpenShell workspace,
// allowing gateway-specific namespaces and retaining compatibility with older
// container names. Ambiguity across namespaces fails closed.
const LookupScript = `
sandbox_container_id() {
  local sandbox_name="${1:-$SANDBOX_NAME}" candidates
  candidates="$(sudo_cmd docker ps \
    --filter 'label=openshell.ai/managed-by=openshell' \
    --filter "label=openshell.ai/sandbox-name=$sandbox_name" \
    --filter 'label=openshell.ai/sandbox-workspace=default' \
    --format '{{.ID}}')" || return 1
  if [ -z "$candidates" ]; then
    candidates="$(sudo_cmd docker ps --format '{{.ID}}\t{{.Names}}' | awk -v prefix="openshell-${sandbox_name}-" 'index($2, prefix) == 1 { print $1 }')" || return 1
  fi
  set -- $candidates
  case "$#" in
    0) return 1 ;;
    1) printf '%s\n' "$1" ;;
    *) printf 'Ambiguous OpenShell sandbox containers for %s\n' "$sandbox_name" >&2; return 1 ;;
  esac
}
# Native OpenShell runs the agent in a nested network namespace. Docker exec
# alone can inspect files but cannot reach the agent's loopback listener.
sandbox_network_exec() {
  local container_id="$1" managed
  shift
  managed="$(sudo_cmd docker inspect -f '{{index .Config.Labels "openshell.ai/managed-by"}}' "$container_id")" || return 1
  if [ "$managed" = "openshell" ]; then
    sudo_cmd openshell sandbox exec --name "$SANDBOX_NAME" -- env HOME=/sandbox "$@" </dev/null
  else
    sudo_cmd docker exec "$container_id" "$@"
  fi
}
`
