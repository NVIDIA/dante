#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
image=$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY/bmc-mock:nico-local
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$(dirname "${BASH_SOURCE[0]}")/pxe-cache.sh"
platform=$(dante_dpf_native_platform)
if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} && -z ${NICO_BMC_SOURCE_PATH:-}${NICO_BMC_SOURCE_REPOSITORY:-}${NICO_BMC_SOURCE_REVISION:-} ]]; then
  if dante_pull_cached_image "$DANTE_DPF_BMC_CACHE_IMAGE" "$platform" "$image"; then
    dante_dpf_push_image "$image"
    exit 0
  else
    status=$?
    [[ $status == 3 ]] || exit "$status"
  fi
fi
NICO_LOCAL_REGISTRY="$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY" \
NICO_BMC_PLATFORM="$platform" NICO_BMC_OUTPUT=load \
  "$DANTE_DPF_SOURCE/examples/nico-local/build-bmc-mock.sh"
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")
[[ $actual == "$platform" ]] || { echo "DPF BMC image $image has platform $actual; expected $platform" >&2; exit 1; }
dante_dpf_push_image "$image"

if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} && -z ${NICO_BMC_SOURCE_PATH:-}${NICO_BMC_SOURCE_REPOSITORY:-}${NICO_BMC_SOURCE_REVISION:-} ]]; then
  dante_publish_cached_image "$image" "$DANTE_DPF_BMC_CACHE_IMAGE"
fi
