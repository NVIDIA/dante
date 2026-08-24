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

readonly WORKSPACES_SUBDIR="ci/workspaces"
# Every dante*.yaml in a workspace is treated as an entrypoint. That covers the
# repository-wide dante.yaml default as well as the canonical NICo filenames the
# generate-nico-microk8s-spark-workspace skill emits.
readonly CONFIG_GLOB="dante*.yaml"

repo_root() {
    cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd
}

ROOT="$(repo_root)"

log() {
    printf '%s\n' "==> $*"
}

fail() {
    printf 'error: %s\n' "$*" >&2
    exit 1
}

EMBED_STUB_DIR=""

# Registered as an EXIT trap rather than a RETURN trap so the stub is removed
# even when `go build` fails and `set -e` aborts the script. Always returns 0 so
# it cannot influence the script's exit status.
cleanup_embed_stub() {
    if [[ -n "${EMBED_STUB_DIR}" ]]; then
        rm -rf "${EMBED_STUB_DIR}"
    fi
    return 0
}

# Build a dante binary suitable for config validation.
#
# pkg/report_visualizer embeds build/* at compile time, and those browser assets
# are produced by the Node and mkdocs steps behind `just dante-build`. Dry-run
# validation never serves them, so stub the embed tree instead of coupling
# workspace validation to frontend and docs build health. The stub is removed
# before this function returns so the working tree stays clean.
build_dante() {
    local dante_src="${ROOT}/src/dante"
    local embed_dir="${dante_src}/pkg/report_visualizer/build"
    local binary="${1}"

    if [[ -e "${embed_dir}" ]]; then
        fail "refusing to stub ${embed_dir} because it already exists; set DANTE_BIN to a prebuilt binary"
    fi

    EMBED_STUB_DIR="${embed_dir}"
    trap cleanup_embed_stub EXIT

    mkdir -p "${embed_dir}/docs"
    printf '%s\n' '<!doctype html><title>stub</title>' >"${embed_dir}/index.html"
    printf '%s\n' '<!doctype html><title>stub</title>' >"${embed_dir}/docs/index.html"

    log "Building dante"
    # core/tasks-registry.go is committed, so the code generator is not needed
    # and running it without the `go fmt` step that `just dante-generate`
    # chains would only churn whitespace.
    ( cd "${dante_src}" && go build -o "${binary}" . )

    cleanup_embed_stub
    EMBED_STUB_DIR=""
}

# Print the config filenames a workspace declares, as basenames, because
# --config names a file inside the workspace rather than a path.
discover_configs() {
    local workspace="${1}"
    local config

    for config in "${workspace}"/${CONFIG_GLOB}; do
        [[ -f "${config}" ]] || continue
        basename "${config}"
    done
}

workspace_has_config() {
    local workspace="${1}"
    local config

    for config in "${workspace}"/${CONFIG_GLOB}; do
        [[ -f "${config}" ]] && return 0
    done
    return 1
}

# Print the top-level workflow names declared by a workspace config.
#
# Workflow names sit at exactly two spaces inside a top-level `workflows:` block,
# which keeps this dependency-free rather than requiring a YAML parser on the
# runner. Dante accepts two spellings for the value and both must be matched:
#
#   deploy-a: task-one, task-two          # inline comma-separated form
#   deploy-b:                             # block form, steps nested below
#     - name: task-one
#
# Matching only the block form silently skips the inline ones, which under-reports
# coverage instead of failing, so the value is deliberately left unanchored here.
# Nested step lines are indented four spaces and so cannot match.
discover_workflows() {
    local config="${1}"

    awk '
        /^workflows:[[:space:]]*(#.*)?$/ { in_workflows = 1; next }
        in_workflows && /^[^[:space:]#]/ { in_workflows = 0 }
        in_workflows && /^  [A-Za-z0-9_.-]+:([[:space:]]|$)/ {
            sub(/^  /, "")
            sub(/:.*$/, "")
            print
        }
    ' "${config}"
}

# Remove the artifacts a dry-run materializes inside the workspace. These are
# execution outputs, not workspace inputs.
#
# The credential files are the synthetic ones a workspace's credentials.sh writes
# for dry-run; see run_workflow. terraform.tfstate is only removed when it carries
# the dry-run marker, which is the same guard credentials.sh applies, so a real
# OpenTofu state left in a workspace by a human is never deleted.
clean_workspace_artifacts() {
    local workspace="${1}"

    rm -rf "${workspace}/reports" "${workspace}/iac" "${workspace}/.dante"
    rm -f "${workspace}/.aws_credentials" "${workspace}/.nemoclaw_env"
    if grep -q 'i-dante-dry-run' "${workspace}/terraform.tfstate" 2>/dev/null; then
        rm -f "${workspace}/terraform.tfstate"
    fi
}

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

    local binary="${DANTE_BIN:-}"
    if [[ -z "${binary}" ]]; then
        binary="$(mktemp -d)/dante"
        build_dante "${binary}"
    fi
    [[ -x "${binary}" ]] || fail "dante binary is not executable: ${binary}"

    local workspace
    for workspace in "${workspaces[@]}"; do
        validate_workspace "${binary}" "$(cd "${workspace}" && pwd)"
    done

    log "All workspaces passed dry-run validation"
}

main "$@"
