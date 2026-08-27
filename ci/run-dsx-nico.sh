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
# --self-target is an experiment for when no Spark exists yet: the machine
# running this becomes its own target over SSH to localhost. It is not a
# substitute for a Spark and does not prove one works. Two concessions make it
# fit on a shared runner, and both are why its result is weaker:
#
#   - The VM lifecycle is dropped from the workflow sequences. Those tasks need
#     /dev/kvm and vhost_vsock on the target, and the shared CPU fleet is
#     non-metal EC2 with no hardware virtualization exposed.
#   - minimum_disk_gb is lowered from the canonical 150. Every shared runner has
#     a 150 GB disk in total, so the canonical floor can never be met.
#
# It also inverts the architecture: a Spark is Arm64 and Machine-a-Tron is
# linux/amd64, so an amd64 self-target run skips the cross-build the real target
# has to do. A pass here says the NICo control plane deploys and tears down; it
# says nothing about Arm64.
#
# Usage:
#   ci/run-dsx-nico.sh --target-host <host> --remote-user <user> \
#       --repository <url> --revision <ref> [--workflow <name>] \
#       [--git-sha <sha>] [--workspace-name <name>] [--workspace-dir <path>] \
#       [--exec-mode standard|dry-run] [--teardown]
#
#   ci/run-dsx-nico.sh --self-target --repository <url> --revision <ref> \
#       [--disk-floor-gb <n>] [...]
#
# SSH_USER and SSH_PASSWORD must be exported. DANTE reads them through the
# ssh.user and ssh.password env aliases because the canonical templates leave
# both empty in YAML. Without SSH_USER the ssh.user default "horde" is used,
# which is never what a real run wants, so both are required up front.
#
# --self-target instead sets SSH_USER to the current user, since the target is
# this machine, and accepts DANTE_SSH_SSHKEYPATH in place of SSH_PASSWORD so a
# throwaway keypair can be used for the loopback connection.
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
    sed -n '5,69p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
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

# Rewrite a generated workspace so it can run against the machine it was
# generated on. See the --self-target notes in the header for why each of these
# is a concession rather than a configuration choice.
#
# Only the workflow *sequences* lose the VM tasks. Their task blocks stay, at two
# spaces, and are simply never reached: Dante runs what a workflow lists, not
# every task defined. The sequence entries are indented four spaces, which is
# what keeps the deletion from matching a task definition.
#
# Called only when the workspace was just generated, so a teardown that reuses an
# existing workspace inherits the already-rewritten files instead of applying
# this twice.
apply_self_target_overrides() {
    local dir="${1}"
    local floor="${2}"
    local config
    local tmp

    for config in "${dir}"/dante*.yaml; do
        tmp="$(mktemp)"
        sed -E \
            -e '/^    - (install-nico-vm-prereqs|deploy-nico-vms|destroy-nico-vms|uninstall-nico-vm-prereqs)$/d' \
            -e "s/^(    minimum_disk_gb:) [0-9]+\$/\1 ${floor}/" \
            "${config}" >"${tmp}"
        mv "${tmp}" "${config}"
    done

    log "Dropped the VM lifecycle and lowered minimum_disk_gb to ${floor}"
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
    local self_target=false
    local disk_floor="50"

    while [[ $# -gt 0 ]]; do
        case "${1}" in
            --workflow) workflow="${2:-}"; shift 2 ;;
            --self-target) self_target=true; shift ;;
            --disk-floor-gb) disk_floor="${2:-}"; shift 2 ;;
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

    # In self-target mode the target is this machine, so its identity is derived
    # rather than supplied. "localhost" rather than 127.0.0.1 because the
    # generator also turns this value into a registry hostname, a Buildx builder
    # name, and Helm resource names, where dots are a liability.
    if [[ "${self_target}" == true ]]; then
        [[ -n "${target_host}" ]] || target_host="localhost"
        [[ -n "${remote_user}" ]] || remote_user="$(id -un)"
        [[ "${disk_floor}" =~ ^[0-9]+$ ]] ||
            fail "--disk-floor-gb must be a whole number of GB, got: ${disk_floor}"
    fi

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
    if [[ "${self_target}" == true ]]; then
        # The target is this machine, so the account is known. Any SSH_USER
        # configured for a real target would be the wrong one here.
        export SSH_USER="${remote_user}"
        [[ -n "${SSH_PASSWORD:-}" || -n "${DANTE_SSH_SSHKEYPATH:-}" ]] ||
            fail "--self-target needs DANTE_SSH_SSHKEYPATH or SSH_PASSWORD; see --help"
    else
        [[ -n "${SSH_USER:-}" ]] || fail "SSH_USER must be exported; see --help"
        [[ -n "${SSH_PASSWORD:-}" ]] || fail "SSH_PASSWORD must be exported; see --help"
    fi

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

    local generated=false
    [[ -f "${workspace_dir}/dante-deploy-nico-microk8s.yaml" ]] || generated=true

    ensure_workspace "${workspace_dir}" "${workspace_name}" "${target_host}" \
        "${remote_user}" "${repository}" "${revision}" "${git_sha}"

    if [[ "${self_target}" == true && "${generated}" == true ]]; then
        apply_self_target_overrides "${workspace_dir}" "${disk_floor}"
    fi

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
    if [[ "${self_target}" == true ]]; then
        log "Self-target: this machine, without the VM lifecycle. Does not prove a Spark works."
    fi
    if [[ "${exec_mode}" == "standard" ]]; then
        log "This run mutates ${target_host} for real."
    fi

    run_dante "${binary}" "${workspace_dir}" "${config}" "${workflow}" "${exec_mode}"

    log "Workflow ${workflow} completed"
}

main "$@"
