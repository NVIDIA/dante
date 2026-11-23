#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
namespace=${NICO_LOCAL_DPF_NAMESPACE:-dpf-operator-system}
kube() { "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"; }
selected_bfb() {
  kube get dpudeployments -n "$namespace" -o json | jq -er '
    [.items[].spec.dpus.bfb // empty] | unique |
    if length == 1 and (.[0] | type == "string" and length > 0)
    then .[0] else error("NICo DPUDeployments must select one unambiguous BFB") end'
}
top_hash=$(<"$NICO_LOCAL_DPU_IMAGE_METADATA_DIR/top-hash")
top_digest=${top_hash#sha256:}
[[ $top_digest =~ ^[0-9a-f]{64}$ ]] || { echo 'invalid built DPU image digest' >&2; exit 1; }
origin=${NICO_LOCAL_DPU_IMAGE_ORIGIN:-http://nico-pxe-external.nico-system.svc.cluster.local:8080/public/blobs/internal/dpu-image}
image_url=${origin%/}/layers/$top_digest/disk.bfb
bfb=$(selected_bfb)
validate_image() {
  kube get "bfb/$bfb" -n "$namespace" -o json | jq -e --arg url "$image_url" \
    '.spec.url == $url' >/dev/null || {
    echo 'selected DPF BFB does not reference the built DPU image' >&2
    return 1
  }
}
validate_image
# The existing control plane can try the image before PXE attachment is ready.
# DPF retries a transient download error only ten minutes after recording it.
# PXE serves the image by now, so age the recorded error; DPF's next reconcile
# then retries at once instead of holding provisioning for that interval.
retry_failed_download() {
  local index patch
  index=$(kube get "bfb/$bfb" -n "$namespace" -o json | jq -r '
    select(.status.phase == "Error") | (.status.conditions // []) |
    map(.type == "Downloaded" and .reason == "Error") | index(true) // empty')
  [[ -n $index ]] || return 0
  patch=$(jq -nc --arg path "/status/conditions/$index" '
    [{op: "test", path: ($path + "/type"), value: "Downloaded"},
     # Refused if DPF has retried and succeeded since the error was read.
     {op: "test", path: ($path + "/reason"), value: "Error"},
     {op: "test", path: "/status/phase", value: "Error"},
     {op: "replace", path: ($path + "/lastTransitionTime"), value: (now - 660 | todate)}]')
  kube patch "bfb/$bfb" -n "$namespace" --subresource=status --type=json -p "$patch" >/dev/null ||
    echo 'could not hasten the DPF boot image retry; waiting for its ten-minute interval' >&2
}
retry_failed_download
echo "Waiting for selected DPF boot image $bfb to be Ready"
kube wait --for=jsonpath='{.status.phase}'=Ready "bfb/$bfb" -n "$namespace" --timeout=20m
[[ $(selected_bfb) == "$bfb" ]] || { echo 'selected DPF BFB changed while waiting' >&2; exit 1; }
validate_image
