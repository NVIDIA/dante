#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Validate the Dante workspaces under ci/workspaces by loading every dante*.yaml
# they contain and executing each declared workflow in dry-run mode.
#
# Dry-run never mutates external systems: pkg/ssh.ConnectWithFallback returns a
# nil client without dialing, and pkg/exec records commands instead of running
# them. That makes the whole DSX task graph verifiable on any ordinary Linux
# runner, with no credentials and no access to NICo hardware.
#
# This complements the snapshot suite that already lives in ci/workspaces. The
# `just dante-check-snapshots` recipes run the single `deploy` workflow of a
# workspace and diff the resulting dante-actions.jsonl, so they assert that
# planned actions do not change. This script instead runs *every* declared
# workflow and only asserts that it resolves and completes, so it covers task
# graphs that no snapshot pins.
#
# Usage:
#   ci/validate-workspaces.sh [workspace-dir ...]
#
# With no arguments every directory under ci/workspaces holding at least one
# dante*.yaml is validated. Set DANTE_BIN to reuse a prebuilt binary and skip the
# build step.

set -euo pipefail

# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

# Run one workflow in dry-run mode.
#
# The committed configs set global.block_on_exit: always per the AGENTS.md
# workflow runtime defaults. With the Visualizer enabled that makes core.Run park
# on `select {}` forever, so BLOCKONEXIT is what keeps CI from hanging.
#
# DRYRUNACTIONLOGENABLED=false is load-bearing now that these workspaces are
# shared with the snapshot suite. tasks.Global.ExecutionFile is envconfig:"-", so
# the dante-actions.jsonl path cannot be redirected out of the workspace; without
# this override a validation run rewrites the committed snapshot of every
# workspace that owns one and silently moves the baseline that
# `just dante-check-snapshots` diffs against.
#
# The environment is scrubbed with `env -i` so ambient SSH_USER, SSH_PASSWORD,
# and other envalias values cannot leak into the resolved config and make results
# depend on who ran the script. A workspace's credentials.sh is then sourced the
# same way `just dante-regenerate-snapshot` sources it, which is what lets
# credential-dependent workspaces resolve: in dry-run those scripts write
# synthetic secrets and a mock state file rather than reading anything real.
# `bash -c` rather than the recipe's `bash -lc` keeps a login profile from
# undoing the scrub.
run_workflow() {
    local binary="${1}"
    local workspace="${2}"
    local config="${3}"
    local workflow="${4}"

    env -i \
        PATH="${PATH:-/usr/bin:/bin}" \
        HOME="${HOME:-/tmp}" \
        USER="${USER:-dante}" \
        DANTE_BIN="${binary}" \
        WORKSPACE="${workspace}" \
        CONFIG="${config}" \
        WORKFLOW="${workflow}" \
        DANTE_GLOBAL_EXECUTIONMODE=dry-run \
        DANTE_GLOBAL_BLOCKONEXIT=never \
        DANTE_GLOBAL_EXITONSUGGESTION=false \
        DANTE_GLOBAL_REPORTER_SUFFIX=dryrun0000000000 \
        DANTE_GLOBAL_DRYRUNACTIONLOGENABLED=false \
        DANTE_TOFU_IACDIRECTORY="${ROOT}/iac" \
        DANTE_NGC_API_KEY=dante-validate-ngc-key \
        TF_S3_BUCKET=dante-validate-bucket \
        DANTE_TOFU_BACKEND_S3_BUCKET=dante-validate-bucket \
        bash -c '
            set -euo pipefail
            if [[ -f "${WORKSPACE}/credentials.sh" ]]; then
                set +u
                # shellcheck disable=SC1090
                source "${WORKSPACE}/credentials.sh" "${WORKSPACE}"
                set -u
            fi
            "${DANTE_BIN}" execute \
                --workspace "${WORKSPACE}" \
                --config "${CONFIG}" \
                --workflow "${WORKFLOW}"
        '
}

# Validate one config. Returns non-zero instead of exiting so a workspace with
# several configs reports every failure rather than only the first.
validate_config() {
    local binary="${1}"
    local workspace="${2}"
    local config="${3}"
    local label
    label="$(basename "${workspace}")/${config}"

    # Resolve the config first. It produces a clearer error than a workflow run
    # when the YAML itself is malformed. `render` prints the resolved config with
    # Go's println, which writes to stderr, so capture both streams and surface
    # them only when the resolve fails.
    local render_output
    if ! render_output="$(env -i PATH="${PATH:-/usr/bin:/bin}" HOME="${HOME:-/tmp}" \
        "${binary}" render --workspace "${workspace}" --config "${config}" 2>&1)"; then
        printf '%s\n' "${render_output}" >&2
        log "FAIL ${label} could not be resolved"
        return 1
    fi

    local workflows=()
    while IFS= read -r workflow; do
        [[ -n "${workflow}" ]] && workflows+=("${workflow}")
    done < <(discover_workflows "${workspace}/${config}")

    if [[ "${#workflows[@]}" -eq 0 ]]; then
        log "FAIL ${label} declares no workflows; check its 'workflows:' block"
        return 1
    fi

    log "${label} declares ${#workflows[@]} workflow(s): ${workflows[*]}"

    local failed=()
    for workflow in "${workflows[@]}"; do
        log "Dry-run ${label}:${workflow}"
        if run_workflow "${binary}" "${workspace}" "${config}" "${workflow}"; then
            log "PASS ${label}:${workflow}"
        else
            log "FAIL ${label}:${workflow}"
            failed+=("${workflow}")
        fi
        clean_workspace_artifacts "${workspace}"
    done

    if [[ "${#failed[@]}" -gt 0 ]]; then
        log "FAIL ${label} failed for: ${failed[*]}"
        return 1
    fi
    return 0
}

validate_workspace() {
    local binary="${1}"
    local workspace="${2}"
    local name
    name="$(basename "${workspace}")"

    local configs=()
    while IFS= read -r config; do
        [[ -n "${config}" ]] && configs+=("${config}")
    done < <(discover_configs "${workspace}")

    if [[ "${#configs[@]}" -eq 0 ]]; then
        fail "workspace ${name} contains no ${CONFIG_GLOB}"
    fi

    log "Validating workspace ${name} (${#configs[@]} config(s): ${configs[*]})"

    local failed=()
    for config in "${configs[@]}"; do
        if ! validate_config "${binary}" "${workspace}" "${config}"; then
            failed+=("${config}")
        fi
    done

    if [[ "${#failed[@]}" -gt 0 ]]; then
        fail "workspace ${name} failed dry-run validation for: ${failed[*]}"
    fi

    log "Workspace ${name} passed"
}

main() {
    local workspaces=("$@")

    if [[ "${#workspaces[@]}" -eq 0 ]]; then
        local candidate
        for candidate in "${ROOT}/${WORKSPACES_SUBDIR}"/*; do
            [[ -d "${candidate}" ]] || continue
            workspace_has_config "${candidate}" || continue
            workspaces+=("${candidate}")
        done
    fi

    if [[ "${#workspaces[@]}" -eq 0 ]]; then
        fail "no workspaces with a ${CONFIG_GLOB} found under ${WORKSPACES_SUBDIR}"
    fi

    local binary
    binary="$(resolve_dante_binary)"

    local workspace
    for workspace in "${workspaces[@]}"; do
        validate_workspace "${binary}" "$(cd "${workspace}" && pwd)"
    done

    log "All workspaces passed dry-run validation"
}

main "$@"
