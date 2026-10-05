#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$(dirname "${BASH_SOURCE[0]}")/bmc-cache.sh"
image=$DANTE_DPF_SUPPORT_REGISTRY/bmc-mock:nico-local
case $(uname -m) in aarch64|arm64) platform=linux/arm64 ;; x86_64|amd64) platform=linux/amd64 ;; *) exit 1 ;; esac
bmc_cached=false
use_bmc_cache=false
if dante_bmc_cache_eligible; then use_bmc_cache=true; fi
if [[ $use_bmc_cache == true ]]; then
  if dante_pull_cached_image "$DANTE_DPF_BMC_CACHE_IMAGE" "$platform" "$image"; then
    dante_bmc_verify_cache_identity "$image"
    docker push "$image"
    bmc_cached=true
  else
    status=$?
    [[ $status == 3 ]] || exit "$status"
  fi
fi
if [[ $bmc_cached != true ]]; then
  NICO_LOCAL_REGISTRY="$DANTE_DPF_SUPPORT_REGISTRY" NICO_BMC_PLATFORM="$platform" NICO_BMC_OUTPUT=push \
    "$DANTE_DPF_SOURCE/examples/nico-local/build-bmc-mock.sh"
  if [[ $use_bmc_cache == true ]]; then
    docker pull --platform "$platform" "$image"
    dante_bmc_verify_cache_identity "$image"
    dante_publish_cached_image "$image" "$DANTE_DPF_BMC_CACHE_IMAGE"
  fi
fi
example=$DANTE_DPF_SOURCE/examples/nico-local-dpf
output=$(mktemp -d)
# Retain build and validation artifacts, including complete source provenance.
if dante_dpf_restore_cni "$output"; then
  :
else
  status=$?
  [[ $status == 3 ]] || exit "$status"
  cni_base=nvcr.io/nvidia/doca/ovs-cni-plugin@sha256:162caeb599709a48bd847beadd9ea158b657158b64a7313ef9d9ea8862ead41e
  input=$(mktemp -d)
  dante_dpf_pull_public_cni "$cni_base"
  container=$(docker create --platform linux/arm64 "$cni_base" /bin/true)
  docker cp "$container:/source-code.tar.gz" "$input/cni-source.tar.gz"
  docker rm "$container" >/dev/null
  "$example/cni-image/build-linked.sh" "$input/cni-source.tar.gz" "$output"
  "$example/cni-image/build-image.sh" "$output"
  dante_dpf_publish_cni "$output"
fi
printf 'Validated DPF CNI artifacts: %s\n' "$output"
