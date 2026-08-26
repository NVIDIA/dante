#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Deploy and destroy a real NICo MicroK8s lab on a DGX Spark.
#
# This is the only entrypoint in ci/ that is expected to mutate real hardware.
# ci/validate-workspaces.sh dry-runs the fixtures under ci/workspaces, and
# ci/run-workspace.sh executes one of those fixtures as-is. Neither can perform a
# real NICo deploy, because every committed fixture pins exec_mode: dry-run and
# points at nico-host.invalid.
#
# So the workspace is generated here instead of committed, from the canonical
# templates in docs/examples/dsx via the generate-nico-microk8s-workspace skill.
# That has three consequences worth knowing before reading further:
#
#   - The generated YAML declares exec_mode: standard, so a run really executes.
#     Pass --exec-mode dry-run to rehearse the whole path without touching the
#     target.
#   - The task list is the canonical one, which includes the 12-VM lifecycle
#     (install-nico-vm-prereqs, deploy-nico-vms) that the ci/workspaces fixtures
#     omit. Nothing here is covered by the snapshot suite.
#   - deploy and destroy live in separate config files, so a teardown has to
#     switch config as well as workflow. See config_for_workflow.
#
# DANTE runs here, on the runner, and drives the target host over SSH. The
# runner therefore needs SSH reachability to --target-host; the target needs the
# disk, architecture support, and outbound network. See ci/workspaces/README.md.
#
# Usage:
#   ci/run-dsx-nico.sh --target-host <host> --remote-user <user> \
#       --repository <url> --revision <ref> [--workflow <name>] \
#       [--git-sha <sha>] [--workspace-name <name>] [--workspace-dir <path>] \
#       [--exec-mode standard|dry-run] [--teardown]
#
# SSH_USER and SSH_PASSWORD must be exported. DANTE reads them through the
# ssh.user and ssh.password env aliases because the canonical templates leave
# both empty in YAML. Without SSH_USER the ssh.user default "horde" is used,
# which is never what a real run wants, so both are required up front.
#
# Optional pass-through credentials, all of which DANTE defaults sensibly when
# absent: NICO_SUDO_PASSWORD, NICO_VM_SUDO_PASSWORD (both default to
# ssh.password), NICO_LIFECYCLE_CLIENT_SECRET, REGISTRY_PULL_USERNAME,
# REGISTRY_PULL_SECRET.
#
# Set DANTE_BIN to reuse a prebuilt binary and skip the build step.

set -euo pipefail

# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

GENERATOR="src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py"

usage() {
    sed -n '5,46p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

# Map a workflow name to the canonical config file that declares it.
#
# The generator emits three files and spreads the lifecycle across them, so
# --workflow alone is enough to identify the config and the caller never has to
# know the filenames. This is also why ci/run-workspace.sh cannot drive a
# teardown here: its --teardown looks for the destroy workflow in the same
# config it was given, and destroy-nico-microk8s is in a different file.
config_for_workflow() {
    case "${1}" in
        deploy-nico-microk8s) printf 'dante-deploy-nico-microk8s.yaml\n' ;;
        destroy-nico-microk8s) printf 'dante-destroy-nico-microk8s.yaml\n' ;;
        deploy-and-destroy-nico-microk8s) printf 'dante-nico-microk8s.yaml\n' ;;
        *) return 1 ;;
    esac
}

# Generate the workspace, or reuse it if a previous step in this job made it.
#
# Reuse is what makes teardown correct rather than just convenient. Regenerating
# would re-resolve --revision through `git ls-remote`, and if the branch moved
# during a long deploy the destroy would target a different image tag than the
# one that was deployed, leaving the old images behind. Generating once and
# reusing pins the whole lifecycle to a single resolved commit.
ensure_workspace() {
    local dir="${1}"
    local name="${2}"
    local target_host="${3}"
    local remote_user="${4}"
    local repository="${5}"
    local revision="${6}"
    local git_sha="${7}"

    if [[ -f "${dir}/dante-deploy-nico-microk8s.yaml" ]]; then
        log "Reusing the workspace already generated at ${dir}"
        return 0
    fi

    local -a args=(
        --dante-repo "${ROOT}"
        --workspace-name "${name}"
        --output "${dir}"
        --target-host "${target_host}"
        --remote-user "${remote_user}"
        --repository "${repository}"
        --revision "${revision}"
    )
    [[ -n "${git_sha}" ]] && args+=(--git-sha "${git_sha}")

    log "Generating the workspace at ${dir}"
    python3 "${ROOT}/${GENERATOR}" "${args[@]}"
}

# Execute one workflow against the generated workspace.
#
# DANTE_GLOBAL_BLOCKONEXIT=never is required, not optional. The canonical
# templates set global.block_on_exit: always and enable the Visualizer, which
# makes core.Run park on `select {}` forever once the workflow finishes. Without
# this the job would hang until its timeout after a successful run.
run_dante() {
    local binary="${1}"
    local workspace="${2}"
    local config="${3}"
    local workflow="${4}"
    local exec_mode="${5}"

    export DANTE_GLOBAL_BLOCKONEXIT=never
    export DANTE_TOFU_IACDIRECTORY="${ROOT}/iac"

    # Only ever set to force a rehearsal down. The generated YAML already says
    # standard, and overriding to standard here would let a --exec-mode typo
    # silently promote a dry run into a real one.
    if [[ "${exec_mode}" == "dry-run" ]]; then
        export DANTE_GLOBAL_EXECUTIONMODE=dry-run
    fi

    "${binary}" execute \
        --workspace "${workspace}" \
        --config "${config}" \
        --workflow "${workflow}"
}

main() {
    local workflow="deploy-and-destroy-nico-microk8s"
    local target_host=""
    local remote_user=""
    local repository=""
    local revision=""
    local git_sha=""
    local workspace_name="dsx-nico"
    local workspace_dir=""
    local exec_mode="standard"
    local teardown=false

    while [[ $# -gt 0 ]]; do
        case "${1}" in
            --workflow) workflow="${2:-}"; shift 2 ;;
            --target-host) target_host="${2:-}"; shift 2 ;;
            --remote-user) remote_user="${2:-}"; shift 2 ;;
            --repository) repository="${2:-}"; shift 2 ;;
            --revision) revision="${2:-}"; shift 2 ;;
            --git-sha) git_sha="${2:-}"; shift 2 ;;
            --workspace-name) workspace_name="${2:-}"; shift 2 ;;
            --workspace-dir) workspace_dir="${2:-}"; shift 2 ;;
            --exec-mode) exec_mode="${2:-}"; shift 2 ;;
            --teardown) teardown=true; shift ;;
            -h | --help) usage; exit 0 ;;
            *) fail "unknown argument: ${1}" ;;
        esac
    done

    [[ -n "${target_host}" ]] || fail "--target-host is required; see --help"
    [[ -n "${remote_user}" ]] || fail "--remote-user is required; see --help"
    [[ -n "${repository}" ]] || fail "--repository is required; see --help"
    [[ -n "${revision}" ]] || fail "--revision is required; see --help"

    case "${exec_mode}" in
        standard | dry-run) ;;
        *) fail "--exec-mode must be standard or dry-run, got: ${exec_mode}" ;;
    esac

    # Checked before anything is generated or built so an unconfigured secret
    # fails in a second rather than after DANTE tries to log in as "horde".
    [[ -n "${SSH_USER:-}" ]] || fail "SSH_USER must be exported; see --help"
    [[ -n "${SSH_PASSWORD:-}" ]] || fail "SSH_PASSWORD must be exported; see --help"

    config_for_workflow "${workflow}" >/dev/null ||
        fail "unsupported workflow: ${workflow}; expected one of deploy-nico-microk8s, destroy-nico-microk8s, deploy-and-destroy-nico-microk8s"

    # In teardown mode the requested workflow names what is being undone. Both
    # deploy shapes are undone by the same destroy workflow: the combined one
    # destroys on its own only when it gets that far, so a failure partway
    # through its deploy phase still needs this.
    if [[ "${teardown}" == true ]]; then
        case "${workflow}" in
            deploy-nico-microk8s | deploy-and-destroy-nico-microk8s)
                workflow="destroy-nico-microk8s"
                ;;
            *)
                log "Nothing to tear down after ${workflow}"
                return 0
                ;;
        esac
        log "Tearing down with ${workflow}"
    fi

    local config
    config="$(config_for_workflow "${workflow}")"

    if [[ -z "${workspace_dir}" ]]; then
        workspace_dir="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/dante-${workspace_name}"
    fi
    mkdir -p "${workspace_dir}"
    workspace_dir="$(cd "${workspace_dir}" && pwd)"

    ensure_workspace "${workspace_dir}" "${workspace_name}" "${target_host}" \
        "${remote_user}" "${repository}" "${revision}" "${git_sha}"

    local config_path="${workspace_dir}/${config}"
    [[ -f "${config_path}" ]] || fail "the generator did not emit ${config}"
    config_declares_workflow "${config_path}" "${workflow}" ||
        fail "${config} declares no workflow ${workflow}"

    local binary
    binary="$(resolve_dante_binary)"

    log "Workspace:   ${workspace_dir}"
    log "Config:      ${config}"
    log "Workflow:    ${workflow}"
    log "Target host: ${target_host}"
    log "Exec mode:   ${exec_mode}"
    if [[ "${exec_mode}" == "standard" ]]; then
        log "This run mutates ${target_host} for real."
    fi

    run_dante "${binary}" "${workspace_dir}" "${config}" "${workflow}" "${exec_mode}"

    log "Workflow ${workflow} completed"
}

main "$@"
