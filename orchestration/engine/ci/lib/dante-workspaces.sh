#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Shared helpers for the ci/ Dante workspace entrypoints.
#
# Sourced by:
#   ci/validate-workspaces.sh  dry-run every workflow of every workspace
#   ci/run-workspace.sh        execute one workflow for real
#
# Both need the same definition of what a workspace is, the same workflow-name
# parser, and the same Go build workaround. Keeping one copy is what stops the
# parser in particular from regressing in only one of them: it silently
# under-reports workflows when it is wrong, rather than failing.
#
# This file only defines variables and functions. Callers are expected to have
# already set `set -euo pipefail`.

# Both paths below are read by the sourcing entrypoints rather than by this file,
# which shellcheck cannot see across a `source`, hence the disables.

# Directory holding the workspaces, relative to the repository root.
# shellcheck disable=SC2034
WORKSPACES_SUBDIR="ci/workspaces"

# Committed snapshots of the workspace that Dante DSX NICo generates, one
# subdirectory per graph shape. Kept here because two entrypoints resolve it:
# ci/check-dsx-nico-snapshot.sh writes it and ci/run-dsx-nico.sh checks against
# it, and a rename that reached only one of them would silently stop comparing.
# shellcheck disable=SC2034
DSX_NICO_SNAPSHOT_SUBDIR="ci/dsx-nico-workspace"

# Every dante*.yaml in a workspace is treated as an entrypoint. That covers the
# repository-wide dante.yaml default as well as the canonical NICo filenames the
# generate-nico-microk8s-workspace skill emits.
CONFIG_GLOB="dante*.yaml"

# Resolved from this file's own location so it is correct no matter which
# entrypoint sourced it or what the caller's working directory is.
DANTE_CI_LIB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "${DANTE_CI_LIB_DIR}/../.." && pwd)"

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

# Build a dante binary.
#
# pkg/report_visualizer embeds build/* at compile time, and those browser assets
# are produced by the Node and mkdocs steps behind `just dante-build`. Neither
# entrypoint here serves them, so stub the embed tree instead of coupling these
# scripts to frontend and docs build health. The stub is removed before this
# function returns so the working tree stays clean.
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

# Resolve DANTE_BIN or build into a temporary directory. Prints the path.
resolve_dante_binary() {
    local binary="${DANTE_BIN:-}"

    if [[ -z "${binary}" ]]; then
        binary="$(mktemp -d)/dante"
        build_dante "${binary}" >&2
    fi
    [[ -x "${binary}" ]] || fail "dante binary is not executable: ${binary}"

    printf '%s\n' "${binary}"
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

# Print a config's task graph: which tasks it defines, and the ordered steps of
# every workflow it declares.
#
# This is deliberately structure only, with no settings. Two configs generated
# for different hosts, revisions, or image tags produce identical output here,
# which is what lets ci/run-dsx-nico.sh compare a workspace it just generated
# against a committed snapshot without the comparison tripping over values.
#
# Both workflow spellings are handled, as in discover_workflows: an inline
# comma-separated list on the workflow's own line, and a nested block whose steps
# are either bare names or `- name: <task>` with settings below. Settings under a
# block step are indented six spaces and so cannot match a step line.
print_task_graph() {
    local config="${1}"

    awk '
        /^tasks:[[:space:]]*(#.*)?$/ { section = "tasks"; print "tasks:"; next }
        /^workflows:[[:space:]]*(#.*)?$/ { section = "workflows"; print "workflows:"; next }
        # Any other top-level key ends the section of interest.
        /^[^[:space:]#]/ { section = ""; next }
        section == "" { next }

        section == "tasks" && /^  [A-Za-z0-9_.-]+:([[:space:]]|$)/ {
            name = $0
            sub(/^  /, "", name)
            sub(/:.*$/, "", name)
            print "  task " name
            next
        }

        section == "workflows" && /^  [A-Za-z0-9_.-]+:/ {
            name = $0
            sub(/^  /, "", name)
            sub(/:.*$/, "", name)
            print "  workflow " name

            inline = $0
            sub(/^  [A-Za-z0-9_.-]+:[[:space:]]*/, "", inline)
            sub(/[[:space:]]*#.*$/, "", inline)
            if (inline != "") {
                count = split(inline, steps, /[[:space:]]*,[[:space:]]*/)
                for (i = 1; i <= count; i++) {
                    if (steps[i] != "") {
                        print "    step " steps[i]
                    }
                }
            }
            next
        }

        section == "workflows" && /^    - / {
            step = $0
            sub(/^    - /, "", step)
            sub(/^name:[[:space:]]*/, "", step)
            sub(/[[:space:]]*#.*$/, "", step)
            if (step != "") {
                print "    step " step
            }
            next
        }
    ' "${config}"
}

config_declares_workflow() {
    local config="${1}"
    local wanted="${2}"
    local candidate

    while IFS= read -r candidate; do
        [[ "${candidate}" == "${wanted}" ]] && return 0
    done < <(discover_workflows "${config}")
    return 1
}

# Remove the artifacts a dry-run materializes inside the workspace. These are
# execution outputs, not workspace inputs.
#
# The credential files are the synthetic ones a workspace's credentials.sh writes
# for dry-run. terraform.tfstate is only removed when it carries the dry-run
# marker, which is the same guard credentials.sh applies, so a real OpenTofu
# state is never deleted.
#
# Only the dry-run validation path calls this. A real run must keep its reports
# and, critically, its OpenTofu state, because a later destroy needs that state.
clean_workspace_artifacts() {
    local workspace="${1}"

    rm -rf "${workspace}/reports" "${workspace}/iac" "${workspace}/.dante"
    rm -f "${workspace}/.aws_credentials" "${workspace}/.nemoclaw_env"
    if grep -q 'i-dante-dry-run' "${workspace}/terraform.tfstate" 2>/dev/null; then
        rm -f "${workspace}/terraform.tfstate"
    fi
}
