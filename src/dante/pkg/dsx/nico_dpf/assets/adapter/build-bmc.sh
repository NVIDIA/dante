#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
bmc=$DANTE_DPF_SOURCE/library/bmc/bmc-mock
image=$("$bmc/image-reference.sh" "$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY")
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$(dirname "${BASH_SOURCE[0]}")/pxe-cache.sh"
platform=$(dante_dpf_native_platform)
if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} ]]; then
  if dante_pull_cached_image "$DANTE_DPF_BMC_CACHE_IMAGE" "$platform" "$image"; then
    dante_dpf_push_image "$image"
    exit 0
  else
    status=$?
    [[ $status == 3 ]] || exit "$status"
  fi
fi
# The builder verifies the source archive and applies its virtual-media and
# firmware patches. The ordinary NICo bmc-mock image lacks these behaviors.
"$bmc/build.sh" "$image"
# configure.py changes the pinned builder to --load. Verify that local output
# before publishing it; pulling its staging tag would require a prior push.
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")
[[ $actual == "$platform" ]] || { echo "DPF BMC image $image has platform $actual; expected $platform" >&2; exit 1; }
dante_dpf_push_image "$image"

if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} ]]; then
  dante_publish_cached_image "$image" "$DANTE_DPF_BMC_CACHE_IMAGE"
fi
