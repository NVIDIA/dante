#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# The existing catalog describes the bundled, pinned and patched BMC. An
# explicit selection of that same source is equivalent to leaving defaults
# implicit. Local worktrees and other revisions retain their source build.
dante_bmc_cache_eligible() {
  [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} &&
     -n ${DANTE_DPF_BMC_SOURCE_REPOSITORY:-} &&
     -n ${DANTE_DPF_BMC_SOURCE_REVISION:-} &&
     -n ${DANTE_DPF_BMC_PATCH_SHA256:-} &&
     -z ${NICO_BMC_SOURCE_PATH:-} &&
     ${NICO_BMC_SOURCE_REPOSITORY:-$DANTE_DPF_BMC_SOURCE_REPOSITORY} == "$DANTE_DPF_BMC_SOURCE_REPOSITORY" &&
     ${NICO_BMC_SOURCE_REVISION:-$DANTE_DPF_BMC_SOURCE_REVISION} == "$DANTE_DPF_BMC_SOURCE_REVISION" ]] || return 1
  # An explicitly configured repository requires a full revision in the source
  # builder. A cache hit must not hide that validation error.
  [[ -z ${NICO_BMC_SOURCE_REPOSITORY:-} || -n ${NICO_BMC_SOURCE_REVISION:-} ]]
}

dante_bmc_verify_cache_identity() {
  local image=$1 identity
  identity=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}} {{index .Config.Labels "io.dante.bmc.runtime-patch.sha256"}}' "$image") || return 1
  [[ $identity == "$DANTE_DPF_BMC_SOURCE_REVISION $DANTE_DPF_BMC_PATCH_SHA256" ]] || {
    printf 'BMC image %s does not match the selected source revision and adapter inputs: expected %s %s; actual %s\n' \
      "$image" "$DANTE_DPF_BMC_SOURCE_REVISION" "$DANTE_DPF_BMC_PATCH_SHA256" "$identity" >&2
    return 1
  }
}
