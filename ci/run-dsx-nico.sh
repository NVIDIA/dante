#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Deploy and destroy a NICo MicroK8s lab, optionally including RMS and StratumSIM.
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
#   - The task list is the canonical one, which includes the scalable VM
#     lifecycle (install-nico-vm-prereqs, deploy-nico-vms, and
#     exercise-nico-machine-flow) that the ci/workspaces fixtures omit.
#   - deploy and destroy live in separate config files, so a teardown has to
#     switch config as well as workflow. See config_for_workflow.
#
# Generating rather than committing would leave the task graph invisible to
# review, which matters more here than anywhere else in ci/: NICo tasks depend on
# side effects of earlier tasks, so the ordering is the thing under test. Two
# checks close that gap, and ci/dsx-nico-workspace/README.md explains the
# contract in full:
#
#   - A snapshot of the generated workspace is committed under
#     ci/dsx-nico-workspace. ci/check-dsx-nico-snapshot.sh asserts the generator
#     still reproduces it byte for byte from pinned inputs, so an edit to the
#     generator or the templates surfaces as a reviewable diff of the task graph
#     instead of silently changing what a deploy runs.
#   - Every run re-derives the graph from the workspace it generated and compares
#     it to that snapshot. Only values differ between the two, never the task
#     list or the ordering, so a mismatch means the run is about to execute a
#     graph nobody reviewed, and it stops instead.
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
#   - The VM lifecycle is dropped. Those tasks need /dev/kvm and vhost_vsock on
#     the target, and the shared CPU fleet is non-metal EC2 with no hardware
#     virtualization exposed. The reduced profile builds native service images
#     with target `images`, omitting VM boot and machine-validation images.
#   - minimum_disk_gb is lowered from the canonical 150. Every shared runner has
#     a 150 GB disk in total, so the canonical floor can never be met.
#
# Both are applied by the generator, via --no-vm-lifecycle and --minimum-disk-gb,
# rather than patched into the generated files here. That is deliberate. Dropping
# tasks is exactly the kind of change that must not be invisible: the generator
# asserts the canonical ordering before removing anything and asserts the reduced
# ordering afterwards, and the reduced graph is committed as its own snapshot. So
# a self-target run executes a graph that was reviewed, not one improvised at
# dispatch time.
#
# The native service build supports amd64 and arm64 runners. A pass here checks
# the NICo control plane on that architecture; it does not validate the Spark VM
# fleet or its boot and machine-validation images.
#
# Usage:
#   ci/run-dsx-nico.sh --target-host <host> --remote-user <user> \
#       --repository <url> --revision <ref> [--workflow <name>] \
#       [--git-sha <sha>] [--workspace-name <name>] [--workspace-dir <path>] \
#       [--machines <M>] [--force-inject <N>] \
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
# DSX_IMAGE_REPOSITORY overrides the generated global.image_registry.repository.
# Authenticate Docker to that registry on the runner and target before standard runs.
#
# The *-rms-stratumsim workflows use the committed profile under
# ci/dsx-nico-workspace/rms-stratumsim, composed with the canonical NICo graph
# in Go. They create and remove the entire lab, including MicroK8s, NICo, RMS,
# and StratumSIM. --self-target uses the runner with the VM lifecycle omitted.
# Runtime inputs are documented in that profile's README.

set -euo pipefail

# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

GENERATOR="src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py"

usage() {
    sed -n '/^# Deploy and destroy/,/^set -euo pipefail/{ /^set -euo pipefail/d; p; }' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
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
        deploy-nico-rms-stratumsim | destroy-nico-rms-stratumsim | deploy-and-destroy-nico-rms-stratumsim)
            printf 'dante-nico-rms-stratumsim.yaml\n' ;;
        *) return 1 ;;
    esac
}

is_rms_stratumsim_workflow() {
    case "${1}" in
        deploy-nico-rms-stratumsim | destroy-nico-rms-stratumsim | deploy-and-destroy-nico-rms-stratumsim) return 0 ;;
        *) return 1 ;;
    esac
}

prepare_rms_stratumsim_workspace() {
    local workspace="${1}" target="${2}" remote_user="${3}" mode="${4}" workflow="${5}" self_target="${6}"
    (
        cd "${ROOT}/src/dante"
        go run ./scripts/prepare_rms_stratumsim \
            --template "${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/addons.yaml" \
            --base-config "${workspace}/.nico-base/dante-nico-microk8s.yaml" \
            --self-target="${self_target}" \
            --workspace "${workspace}" --target-host "${target}" \
            --remote-user "${remote_user}" --exec-mode "${mode}" \
            --iac-directory "${ROOT}/iac" --workflow "${workflow}"
    )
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
    local no_vm_lifecycle="${8}"
    local disk_floor="${9}"
    local machines="${10}"
    local force_inject="${11}"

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
        --image-repository "${DSX_IMAGE_REPOSITORY:-nvcr.io/0494871591892252/devtech-core}"
        --machines "${machines}"
        --force-inject "${force_inject}"
    )
    [[ -n "${git_sha}" ]] && args+=(--git-sha "${git_sha}")
    if [[ "${no_vm_lifecycle}" == true ]]; then
        args+=(--no-vm-lifecycle --minimum-disk-gb "${disk_floor}")
    fi

    log "Generating the workspace at ${dir}"
    python3 "${ROOT}/${GENERATOR}" "${args[@]}"
}

# Refuse to run a task graph that does not match the committed snapshot.
#
# The snapshot under ci/dsx-nico-workspace is what a reviewer reads to know what
# a deploy does. This is what makes reading it worthwhile: it compares the task
# list and the workflow orderings, which are identical across runs, and ignores
# values like the target host and the resolved image tag, which are not. So this
# passes for any host while still failing if the graph itself moved.
#
# It also covers the reuse path, where the workspace on disk was generated by an
# earlier step rather than by this invocation, which is exactly the case a
# teardown takes.
assert_graph_matches_snapshot() {
    local workspace="${1}"
    local snapshot="${2}"
    local config
    local name
    local update_command="ci/check-dsx-nico-snapshot.sh --update"
    if [[ "${snapshot}" == "${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/"* ]]; then
        update_command="ci/check-rms-stratumsim-workspace.sh --update-snapshots"
    fi

    [[ -d "${snapshot}" ]] ||
        fail "missing workspace snapshot ${snapshot}; run ${update_command}"

    for config in "${workspace}"/dante*.yaml; do
        name="$(basename "${config}")"
        [[ -f "${snapshot}/${name}" ]] ||
            fail "the snapshot ${snapshot} has no ${name}; run ${update_command}"

        if ! diff -u \
            --label "${name} (reviewed snapshot)" \
            --label "${name} (generated for this run)" \
            <(print_task_graph "${snapshot}/${name}") \
            <(print_task_graph "${config}") >&2
        then
            printf 'error: the generated task graph for %s does not match its reviewed snapshot\n' "${name}" >&2
            printf 'This run would execute a graph nobody reviewed, so it stops here.\n' >&2
            printf 'If the change is intended, run %s and review the result.\n' "${update_command}" >&2
            exit 1
        fi
    done

    log "Task graph matches the reviewed snapshot in ${snapshot#"${ROOT}/"}"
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

    # Registry login is complete; build subprocesses use Docker's stored auth.
    unset DSX_NVCR_KEY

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
    local machines="3"
    local force_inject="1"

    while [[ $# -gt 0 ]]; do
        case "${1}" in
            --workflow) workflow="${2:-}"; shift 2 ;;
            --self-target) self_target=true; shift ;;
            --disk-floor-gb) disk_floor="${2:-}"; shift 2 ;;
            --machines) machines="${2:-}"; shift 2 ;;
            --force-inject) force_inject="${2:-}"; shift 2 ;;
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
    [[ "${machines}" =~ ^[0-9]+$ ]] && (( machines >= 1 && machines <= 99 )) ||
        fail "--machines must be between 1 and 99, got: ${machines}"
    [[ "${force_inject}" =~ ^[0-9]+$ ]] && (( force_inject <= machines )) ||
        fail "--force-inject must be between 0 and --machines, got: ${force_inject}"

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
        fail "unsupported workflow: ${workflow}; use a NICo MicroK8s or RMS/StratumSIM deploy/destroy workflow"

    # In teardown mode the requested workflow names what is being undone. Both
    # deploy shapes are undone by the same destroy workflow: the combined one
    # destroys on its own only when it gets that far, so a failure partway
    # through its deploy phase still needs this.
    if [[ "${teardown}" == true ]]; then
        case "${workflow}" in
            deploy-nico-microk8s | deploy-and-destroy-nico-microk8s)
                workflow="destroy-nico-microk8s"
                ;;
            deploy-nico-rms-stratumsim | deploy-and-destroy-nico-rms-stratumsim)
                workflow="destroy-nico-rms-stratumsim"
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
    # A failed preflight may not have prepared anything. Automatic failure
    # cleanup must not construct a new identity and remove an existing lab.
    if is_rms_stratumsim_workflow "${workflow}" && [[ "${teardown}" == true ]] &&
        [[ ! -f "${workspace_dir}/${config}" || ! -f "${workspace_dir}/.rms-stratumsim-started" ]]; then
        log "RMS/StratumSIM execution never started; nothing to tear down"
        return 0
    fi
    mkdir -p "${workspace_dir}"
    workspace_dir="$(cd "${workspace_dir}" && pwd)"

    if is_rms_stratumsim_workflow "${workflow}"; then
        # Generate the NICo base only for first preparation. Cleanup reuses the
        # published full configuration even if its source inputs disappeared.
        if [[ ! -f "${workspace_dir}/${config}" ]]; then
            ensure_workspace "${workspace_dir}/.nico-base" "${workspace_name}" "${target_host}" \
                "${remote_user}" "${repository}" "${revision}" "${git_sha}" \
                "${self_target}" "${disk_floor}" "${machines}" "${force_inject}"
        fi
        prepare_rms_stratumsim_workspace "${workspace_dir}" "${target_host}" "${remote_user}" "${exec_mode}" "${workflow}" "${self_target}"
    else
        ensure_workspace "${workspace_dir}" "${workspace_name}" "${target_host}" \
            "${remote_user}" "${repository}" "${revision}" "${git_sha}" \
            "${self_target}" "${disk_floor}" "${machines}" "${force_inject}"
    fi

    # Checked before the binary is built so a graph mismatch fails in seconds
    # rather than after a Go build.
    local snapshot="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/canonical"
    if is_rms_stratumsim_workflow "${workflow}"; then
        snapshot="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/canonical"
        if [[ "${self_target}" == true ]]; then
            snapshot="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/no-vm-lifecycle"
        fi
    elif [[ "${self_target}" == true ]]; then
        snapshot="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/no-vm-lifecycle"
    fi
    assert_graph_matches_snapshot "${workspace_dir}" "${snapshot}"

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
    if is_rms_stratumsim_workflow "${workflow}"; then
        log "Scope:       Full NICo, MicroK8s, RMS and StratumSIM lifecycle"
    else
        log "VM groups:   ${machines} (${force_inject} direct, $((machines - force_inject)) full lifecycle)"
    fi
    log "Exec mode:   ${exec_mode}"
    if [[ "${self_target}" == true ]]; then
        log "Self-target: this machine, without the VM lifecycle. Does not prove a Spark works."
    fi
    if [[ "${exec_mode}" == "standard" ]]; then
        log "This run mutates ${target_host} for real."
    fi

    # Preparation or a failed binary build cannot have changed the cluster.
    # Only permit automatic cleanup once a deploy can actually start executing.
    if is_rms_stratumsim_workflow "${workflow}" && [[ "${workflow}" != "destroy-nico-rms-stratumsim" ]]; then
        touch "${workspace_dir}/.rms-stratumsim-started"
    fi
    run_dante "${binary}" "${workspace_dir}" "${config}" "${workflow}" "${exec_mode}"

    log "Workflow ${workflow} completed"
}

main "$@"
