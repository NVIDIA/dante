#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Execute one workflow of one Dante workspace under ci/workspaces.
#
# This is the real-run counterpart to ci/validate-workspaces.sh, and it differs
# in three deliberate ways:
#
#   - It does not set DANTE_GLOBAL_EXECUTIONMODE. Whatever global.exec_mode the
#     workspace YAML declares is what runs. Every config committed under
#     ci/workspaces that pins "dry-run" therefore stays a dry-run here, and the
#     configs that leave exec_mode unset take the "standard" default from
#     tasks.GlobalConfig and really execute.
#   - It does not scrub the environment. Validation uses `env -i` so results
#     cannot depend on ambient SSH_USER, NGC_API_KEY, or AWS variables; a real
#     run needs exactly those, so they are passed through.
#   - It does not delete workspace artifacts afterwards. reports/ is the record
#     of the run, and terraform.tfstate is required by any later destroy.
#
# Usage:
#   ci/run-workspace.sh <workspace> --workflow <name> [--config <file>] [--teardown]
#
# <workspace> is either a directory path or a bare name under ci/workspaces.
# --teardown runs the destroy workflow that corresponds to --workflow instead of
# the workflow itself, and is a no-op when no such workflow is declared.
#
# Set DANTE_BIN to reuse a prebuilt binary and skip the build step.

set -euo pipefail

# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

usage() {
    sed -n '6,26p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

# Derive the destroy workflow that undoes a given workflow.
#
# Every workspace in this repository pairs deploy-X with destroy-X: `deploy` with
# `destroy`, `deploy-nico-microk8s-spark` with `destroy-nico-microk8s-spark`,
# `deploy-nemoclaw-all` with `destroy-nemoclaw-all`. Rewriting the leading verb
# is therefore enough, and the caller checks the result actually exists rather
# than trusting the convention.
derive_destroy_workflow() {
    local workflow="${1}"

    case "${workflow}" in
        deploy) printf 'destroy\n' ;;
        deploy-*) printf 'destroy-%s\n' "${workflow#deploy-}" ;;
        *) return 1 ;;
    esac
}

# Report the execution mode the config declares, for the run banner.
#
# The point of this script is that the YAML decides, so the operator should be
# told which mode they are about to get before anything runs. An unset exec_mode
# means the "standard" default from tasks.GlobalConfig, which really executes.
declared_exec_mode() {
    local config="${1}"
    local mode

    mode="$(awk '
        /^global:/ { in_global = 1; next }
        in_global && /^[^[:space:]#]/ { in_global = 0 }
        in_global && /^  exec_mode:[[:space:]]*/ {
            sub(/^  exec_mode:[[:space:]]*/, "")
            gsub(/"|'"'"'/, "")
            sub(/[[:space:]]*#.*$/, "")
            print
            exit
        }
    ' "${config}")"

    if [[ -z "${mode}" ]]; then
        printf 'standard (unset in YAML, using the tasks.GlobalConfig default)\n'
    else
        printf '%s\n' "${mode}"
    fi
}

# Execute one workflow against a workspace.
#
# DANTE_GLOBAL_BLOCKONEXIT=never is required, not optional. The committed configs
# set global.block_on_exit: always per the AGENTS.md workflow runtime defaults,
# and with the Visualizer enabled that makes core.Run park on `select {}` forever
# once the workflow finishes. Without this override the job would hang until it
# hit the timeout, after a successful run.
#
# A workspace's credentials.sh is sourced when present, the same way
# ci/validate-workspaces.sh and `just dante-regenerate-snapshot` source it. In
# standard mode those scripts read real credentials from the environment and fail
# loudly when a required one is missing, which is the behaviour we want here.
run_dante() {
    local binary="${1}"
    local workspace="${2}"
    local config="${3}"
    local workflow="${4}"

    export DANTE_GLOBAL_BLOCKONEXIT=never
    export DANTE_TOFU_IACDIRECTORY="${ROOT}/iac"

    if [[ -f "${workspace}/credentials.sh" ]]; then
        log "Sourcing credentials.sh"
        set +u
        # shellcheck disable=SC1090
        source "${workspace}/credentials.sh" "${workspace}"
        set -u
    fi

    "${binary}" execute \
        --workspace "${workspace}" \
        --config "${config}" \
        --workflow "${workflow}"
}

main() {
    local workspace_arg=""
    local config="dante.yaml"
    local workflow=""
    local teardown=false

    while [[ $# -gt 0 ]]; do
        case "${1}" in
            --config)
                config="${2:-}"
                shift 2
                ;;
            --workflow)
                workflow="${2:-}"
                shift 2
                ;;
            --teardown)
                teardown=true
                shift
                ;;
            -h | --help)
                usage
                exit 0
                ;;
            -*)
                fail "unknown option: ${1}"
                ;;
            *)
                [[ -n "${workspace_arg}" ]] && fail "unexpected argument: ${1}"
                workspace_arg="${1}"
                shift
                ;;
        esac
    done

    [[ -n "${workspace_arg}" ]] || fail "a workspace is required; see --help"
    [[ -n "${workflow}" ]] || fail "--workflow is required; see --help"

    # Accept either a path or a bare workspace name.
    local workspace="${workspace_arg}"
    [[ -d "${workspace}" ]] || workspace="${ROOT}/${WORKSPACES_SUBDIR}/${workspace_arg}"
    [[ -d "${workspace}" ]] || fail "no such workspace: ${workspace_arg}"
    workspace="$(cd "${workspace}" && pwd)"

    local name
    name="$(basename "${workspace}")"

    local config_path="${workspace}/${config}"
    if [[ ! -f "${config_path}" ]]; then
        local available
        available="$(discover_configs "${workspace}" | tr '\n' ' ')"
        fail "workspace ${name} has no ${config}; available: ${available:-none}"
    fi

    # In teardown mode the requested workflow names the thing being undone, so
    # swap in its destroy counterpart before validating anything.
    if [[ "${teardown}" == true ]]; then
        local destroy_workflow
        if ! destroy_workflow="$(derive_destroy_workflow "${workflow}")"; then
            log "No destroy workflow corresponds to ${workflow}; nothing to tear down"
            return 0
        fi
        if ! config_declares_workflow "${config_path}" "${destroy_workflow}"; then
            log "${name}/${config} declares no ${destroy_workflow}; nothing to tear down"
            return 0
        fi
        log "Tearing down with ${destroy_workflow}"
        workflow="${destroy_workflow}"
    fi

    if ! config_declares_workflow "${config_path}" "${workflow}"; then
        local available
        available="$(discover_workflows "${config_path}" | tr '\n' ' ')"
        fail "${name}/${config} declares no workflow ${workflow}; available: ${available:-none}"
    fi

    local binary
    binary="$(resolve_dante_binary)"

    log "Workspace:  ${name}"
    log "Config:     ${config}"
    log "Workflow:   ${workflow}"
    log "Exec mode:  $(declared_exec_mode "${config_path}")"

    run_dante "${binary}" "${workspace}" "${config}" "${workflow}"

    log "Workflow ${workflow} completed"
}

main "$@"
