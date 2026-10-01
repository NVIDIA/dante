#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Exercise the real runner and task loader without SSH or a live cluster.
set -euo pipefail
# shellcheck source=ci/lib/dante-workspaces.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/dante-workspaces.sh"

update_snapshots=false
if [[ "${1:-}" == "--update-snapshots" && "$#" -eq 1 ]]; then
    update_snapshots=true
elif [[ "$#" -ne 0 ]]; then
    fail "usage: $0 [--update-snapshots]"
fi

scratch="$(mktemp -d)"
trap 'rm -rf "${scratch}"' EXIT
export SSH_USER=dante-ci SSH_PASSWORD=dante-ci
export DSX_STRATUMSIM_IMAGE=registry.invalid/stratumsim:ci-v1
export DSX_STRATUMSIM_DATASET_FILE="${scratch}/source.yaml"
export DSX_STRATUMSIM_RACKS=rack-a
export DSX_RMS_CHART_ARCHIVE="${scratch}/rms-chart.tgz"
export DSX_RMS_IMAGE_REPOSITORY=registry.invalid/rms DSX_RMS_IMAGE_TAG=ci-v1
export DSX_RMS_REPOSITORY=dsx-ai-factory/nv-rms DSX_RMS_REVISION=5db9c6b3c3805a8549920111c097358d67b4c2c4
export DSX_STRATUM_REPOSITORY=ssh://git@gitlab-master.nvidia.com:12051/dcgm/stratum/stratum.git
export DSX_STRATUM_REVISION=7e3296a19ec584055b52c52e4f5ea60454ee4361
export DSX_KUBECONFIG_PATH=/home/dante-ci/.kube/config
export DSX_STRATUMSIM_DATASET_YAML=""
export DSX_SIM_REGISTRY_CONFIG_JSON='{"auths":{"registry.invalid":{"auth":"Y2k6Y2k="}}}'
mkdir "${scratch}/helm"
printf 'apiVersion: v2\nname: rack-manager\nversion: 1.0.0\n' >"${scratch}/helm/Chart.yaml"
COPYFILE_DISABLE=1 tar -czf "${DSX_RMS_CHART_ARCHIVE}" -C "${scratch}" helm

cat >"${DSX_STRATUMSIM_DATASET_FILE}" <<'YAML'
name: CI validation fixture
equipment:
  - {label: rack-a, type: rack}
  - label: compute-a
    type: dgx-h100
    container: rack-a
    protocols:
      - {type: Redfish, address: 0.0.0.0, port: 19001}
YAML

# Byte-for-byte snapshots make the complete graph and its cleanup policies
# reviewable. All preparation inputs are synthetic and independent of a cluster.
for variant in canonical no-vm-lifecycle; do
    self_target=false
    [[ "${variant}" != no-vm-lifecycle ]] || self_target=true
    snapshot="${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/${variant}/dante-nico-rms-stratumsim.yaml"
    generated="${scratch}/snapshot-${variant}"
    (
        cd "${ROOT}/src/dante"
        go run ./scripts/prepare_rms_stratumsim \
            --base-config "${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/${variant}/dante-nico-microk8s.yaml" \
            --template "${ROOT}/${DSX_NICO_SNAPSHOT_SUBDIR}/rms-stratumsim/addons.yaml" \
            --workspace "${generated}" --target-host nico-host.invalid --remote-user dante-ci \
            --self-target="${self_target}" --exec-mode standard --iac-directory /opt/dante/iac \
            --workflow deploy-nico-rms-stratumsim
    )
    if [[ "${update_snapshots}" == true ]]; then
        mkdir -p "$(dirname "${snapshot}")"
        cp "${generated}/dante-nico-rms-stratumsim.yaml" "${snapshot}"
        log "Updated full lifecycle snapshot: ${variant}"
    else
        diff -u "${snapshot}" "${generated}/dante-nico-rms-stratumsim.yaml" ||
            fail "full lifecycle snapshot changed; review and run $0 --update-snapshots"
    fi
done

export DANTE_BIN
DANTE_BIN="$(resolve_dante_binary)"

run_profile() {
    local workspace="${1}" workflow="${2}"
    shift 2
    "${ROOT}/ci/run-dsx-nico.sh" \
        --workspace-dir "${workspace}" --workflow "${workflow}" \
        --exec-mode dry-run --target-host nico-host.invalid --remote-user dante-ci \
        --repository https://github.com/NVIDIA/infra-controller.git --revision main \
        --git-sha 0000000000000000000000000000000000000000 "$@"
}

workspace="${scratch}/prepared"
run_profile "${workspace}" deploy-nico-rms-stratumsim
cp "${workspace}/dante-nico-rms-stratumsim.yaml" "${scratch}/original.yaml"
run_profile "${scratch}/self-target" deploy-nico-rms-stratumsim --self-target

# The original dataset and image inputs can disappear between deployment and
# cleanup. Every subsequent call must reuse the exact prepared configuration.
rm "${DSX_STRATUMSIM_DATASET_FILE}" "${DSX_RMS_CHART_ARCHIVE}"
rm -rf "${workspace}/.nico-base" "${scratch}/self-target/.nico-base"
unset DSX_STRATUMSIM_DATASET_FILE DSX_STRATUMSIM_IMAGE DSX_STRATUMSIM_RACKS
unset DSX_RMS_CHART_ARCHIVE DSX_RMS_IMAGE_REPOSITORY DSX_RMS_IMAGE_TAG DSX_SIM_REGISTRY_CONFIG_JSON
for workflow in deploy-nico-rms-stratumsim destroy-nico-rms-stratumsim deploy-and-destroy-nico-rms-stratumsim; do
    run_profile "${workspace}" "${workflow}"
    run_profile "${scratch}/self-target" "${workflow}" --self-target
done

# Preserve a deploy failure's exit code, then exercise the same teardown route
# used by Actions. The stub simulates process failure after execution starts.
printf '#!/usr/bin/env bash\nexit 42\n' >"${scratch}/fail-deploy"
chmod +x "${scratch}/fail-deploy"
if DANTE_BIN="${scratch}/fail-deploy" run_profile "${workspace}" deploy-nico-rms-stratumsim; then
    fail "runner swallowed a failed deployment"
else
    [[ "$?" -eq 42 ]] || fail "runner changed the deployment failure status"
fi
run_profile "${workspace}" deploy-nico-rms-stratumsim --teardown
cmp "${scratch}/original.yaml" "${workspace}/dante-nico-rms-stratumsim.yaml"

# A reused workspace cannot silently switch between the full VM graph and
# the runner graph without VMs, even if a caller gives the same host/user.
if run_profile "${workspace}" deploy-nico-rms-stratumsim --self-target >"${scratch}/mismatch.log" 2>&1; then
    fail "prepared workspace accepted a different self-target mode"
fi

# A fresh destroy needs no deploy artifacts. Failure cleanup must not invent a
# fresh workspace when no execution began. A missing binary must be irrelevant
# to this no-op; resolving it would fail the check.
run_profile "${scratch}/destroy-only" destroy-nico-rms-stratumsim
DANTE_BIN="${scratch}/missing-binary" run_profile "${scratch}/never-started" deploy-nico-rms-stratumsim --teardown
[[ ! -e "${scratch}/never-started/dante-nico-rms-stratumsim.yaml" ]] || fail "teardown prepared a fresh workspace"

# A fully prepared workspace still cannot trigger automatic cleanup if the
# deployment never reached execution (for example, the binary build failed).
rm "${workspace}/.rms-stratumsim-started"
DANTE_BIN="${scratch}/missing-binary" run_profile "${workspace}" deploy-nico-rms-stratumsim --teardown

log "Full NICo/RMS/StratumSIM profile: both lifecycle variants and cleanup checks passed"
