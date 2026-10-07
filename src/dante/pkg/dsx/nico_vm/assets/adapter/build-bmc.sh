#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
image=$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY/bmc-mock:nico-local
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$(dirname "${BASH_SOURCE[0]}")/pxe-cache.sh"
source "$(dirname "${BASH_SOURCE[0]}")/bmc-cache.sh"
platform=$(dante_dpf_native_platform)
use_cache=false
if dante_bmc_cache_eligible; then use_cache=true; fi
if [[ $use_cache == true ]]; then
  if dante_pull_cached_image "$DANTE_DPF_BMC_CACHE_IMAGE" "$platform" "$image"; then
    dante_bmc_verify_cache_identity "$image"
    dante_dpf_push_image "$image"
    exit 0
  else
    status=$?
    [[ $status == 3 ]] || exit "$status"
  fi
fi
if [[ ${DANTE_DPF_VM_IMAGES_ONLY:-false} == true ]]; then
  echo 'VM image builds require the published BMC container; container build fallback is disabled' >&2
  exit 1
fi
NICO_LOCAL_REGISTRY="$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY" \
NICO_BMC_PLATFORM="$platform" NICO_BMC_OUTPUT=load \
  "$DANTE_DPF_SOURCE/examples/nico-local/build-bmc-mock.sh"
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")
[[ $actual == "$platform" ]] || { echo "DPF BMC image $image has platform $actual; expected $platform" >&2; exit 1; }
if [[ $use_cache == true ]]; then dante_bmc_verify_cache_identity "$image"; fi
dante_dpf_push_image "$image"

if [[ $use_cache == true ]]; then
  dante_publish_cached_image "$image" "$DANTE_DPF_BMC_CACHE_IMAGE"
fi
