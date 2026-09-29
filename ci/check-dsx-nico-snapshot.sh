#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Verify the committed DSX NICo workspace snapshots still match the generator.
#
# `Dante DSX NICo` generates its workspace at dispatch time rather than reading a
# committed one, because everything under ci/workspaces pins exec_mode: dry-run
# and a non-routable host. That would normally make the deployed task graph
# invisible to review. This is what keeps it visible: ci/dsx-nico-workspace holds
# a snapshot of the generated result, and this script asserts the generator still
# reproduces it byte for byte from pinned inputs.
#
# So a change to the generator or to the canonical templates in docs/examples/dsx
# cannot quietly change what a real deploy runs. It either reproduces the
# snapshot, or this fails and the diff of the task graph has to be committed and
# reviewed. Run with --update to accept an intended change.
#
# Two variants are snapshotted, one per graph shape a run can execute:
#
#   canonical        what a real Spark deploy runs, VM lifecycle included.
#   no-vm-lifecycle  what --self-target runs, with native service images,
#                    no VM lifecycle, and a lowered build-host disk floor.
#
# Only the dante*.yaml configs are snapshotted. The generated README.md is
# operator documentation and cannot change what executes, so committing it here
# would add drift to review without adding coverage.
#
# The inputs below are pinned so the output is deterministic and the check needs
# no network. In particular --git-sha is passed explicitly: without it the
# generator resolves --revision through `git ls-remote`, which would make the
# snapshot depend on whatever infra-controller main points at today.
#
# Values, unlike the graph, differ on every real run. That is fine and is why
# ci/run-dsx-nico.sh compares only the task graph at dispatch time, via
# print_task_graph, rather than comparing files. This script is the stricter of
# the two checks and the reason the looser one is trustworthy.
#
# Usage:
#   ci/check-dsx-nico-snapshot.sh            # verify, fail on drift
#   ci/check-dsx-nico-snapshot.sh --update   # regenerate and accept the result

set -euo pipefail

# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

GENERATOR="src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py"

SNAPSHOT_WORKSPACE_NAME="dsx-nico"
SNAPSHOT_TARGET_HOST="nico-host.invalid"
SNAPSHOT_REMOTE_USER="dante-ci"
SNAPSHOT_REPOSITORY="https://github.com/NVIDIA/infra-controller.git"
SNAPSHOT_REVISION="main"
SNAPSHOT_GIT_SHA="0000000000000000000000000000000000000000"

# Matches the --disk-floor-gb default in ci/run-dsx-nico.sh. A run that
# overrides it still passes the dispatch-time graph check, which ignores values.
SNAPSHOT_DISK_FLOOR_GB="50"

VARIANTS=(canonical no-vm-lifecycle)
CONFIG_FILES=(
    dante-deploy-nico-microk8s.yaml
    dante-destroy-nico-microk8s.yaml
    dante-nico-microk8s.yaml
)

usage() {
    sed -n '6,42p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

SCRATCH=""

cleanup_scratch() {
    if [[ -n "${SCRATCH}" ]]; then
        rm -rf "${SCRATCH}"
    fi
    return 0
}

generate_variant() {
    local variant="${1}"
    local output="${2}"
    local -a extra=()

    case "${variant}" in
        canonical) ;;
        no-vm-lifecycle)
            extra=(--no-vm-lifecycle --minimum-disk-gb "${SNAPSHOT_DISK_FLOOR_GB}")
            ;;
        *) fail "unknown snapshot variant: ${variant}" ;;
    esac

    python3 "${ROOT}/${GENERATOR}" \
        --dante-repo "${ROOT}" \
        --workspace-name "${SNAPSHOT_WORKSPACE_NAME}" \
        --output "${output}" \
        --target-host "${SNAPSHOT_TARGET_HOST}" \
        --remote-user "${SNAPSHOT_REMOTE_USER}" \
        --repository "${SNAPSHOT_REPOSITORY}" \
        --revision "${SNAPSHOT_REVISION}" \
        --git-sha "${SNAPSHOT_GIT_SHA}" \
        "${extra[@]+"${extra[@]}"}" >/dev/null
}

main() {
    local update=false

    while [[ $# -gt 0 ]]; do
        case "${1}" in
            --update) update=true; shift ;;
            -h | --help) usage; exit 0 ;;
            *) fail "unknown argument: ${1}" ;;
        esac
    done

    command -v python3 >/dev/null || fail "python3 is required to generate the snapshot"

    SCRATCH="$(mktemp -d)"
    trap cleanup_scratch EXIT

    local drift=false
    local variant
    local config
    local generated
    local committed

    for variant in "${VARIANTS[@]}"; do
        generated="${SCRATCH}/${variant}"
        committed="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/${variant}"

        log "Generating the ${variant} workspace"
        generate_variant "${variant}" "${generated}"

        if [[ "${update}" == true ]]; then
            # Replaced wholesale so a config that the generator stopped emitting
            # does not linger in the snapshot.
            rm -rf "${committed}"
            mkdir -p "${committed}"
            for config in "${CONFIG_FILES[@]}"; do
                [[ -f "${generated}/${config}" ]] ||
                    fail "the generator did not emit ${config} for ${variant}"
                cp "${generated}/${config}" "${committed}/${config}"
            done
            log "Updated ${DSX_NICO_SNAPSHOT_SUBDIR}/${variant}"
            continue
        fi

        [[ -d "${committed}" ]] ||
            fail "missing snapshot ${DSX_NICO_SNAPSHOT_SUBDIR}/${variant}; run ${0##*/} --update"

        for config in "${CONFIG_FILES[@]}"; do
            [[ -f "${generated}/${config}" ]] ||
                fail "the generator did not emit ${config} for ${variant}"
            if [[ ! -f "${committed}/${config}" ]]; then
                printf 'error: %s/%s/%s is missing\n' "${DSX_NICO_SNAPSHOT_SUBDIR}" "${variant}" "${config}" >&2
                drift=true
                continue
            fi
            if ! diff -u \
                "${committed}/${config}" "${generated}/${config}" \
                --label "${DSX_NICO_SNAPSHOT_SUBDIR}/${variant}/${config} (committed)" \
                --label "${variant}/${config} (generated)"
            then
                drift=true
            fi
        done

        # Catch a file that is committed but no longer generated, which the loop
        # above cannot see.
        while IFS= read -r config; do
            printf 'error: %s/%s/%s is committed but no longer generated\n' \
                "${DSX_NICO_SNAPSHOT_SUBDIR}" "${variant}" "${config}" >&2
            drift=true
        done < <(
            comm -23 \
                <(cd "${committed}" && ls) \
                <(printf '%s\n' "${CONFIG_FILES[@]}" | sort)
        )
    done

    if [[ "${drift}" == true ]]; then
        printf '\n' >&2
        printf 'error: the committed DSX NICo workspace snapshot is out of date.\n' >&2
        printf 'The task graph a real deploy runs has changed. Review the diff above, then run\n' >&2
        printf '  ci/check-dsx-nico-snapshot.sh --update\n' >&2
        printf 'and commit the result so the change is reviewable.\n' >&2
        exit 1
    fi

    if [[ "${update}" == false ]]; then
        log "The DSX NICo workspace snapshot is current"
    fi
}

main "$@"
