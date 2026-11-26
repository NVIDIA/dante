#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

if [[ -n ${DANTE_DPF_IMAGE_CACHE_HELPERS:-} ]]; then
  dante_dpf_helper=$(mktemp)
  printf '%s' "$DANTE_DPF_IMAGE_CACHE_HELPERS" | base64 -d >"$dante_dpf_helper"
  source "$dante_dpf_helper"
  rm -f -- "$dante_dpf_helper"
fi

# This pinned NVIDIA base is public. Organization-scoped NVCR credentials can
# deny access to it, so keep its pull separate from authenticated cache pushes.
# The upstream image-packaging script uses the same anonymous pull policy.
dante_dpf_pull_public_cni() (
  dante_dpf_anonymous_config=$(mktemp -d) || return 1
  trap 'rm -rf -- "$dante_dpf_anonymous_config"' EXIT
  docker --config "$dante_dpf_anonymous_config" pull --platform linux/arm64 "$1"
)

dante_dpf_restore_cni() {
  local output=$1 status container digest image id
  local platform=linux/${DANTE_DPF_CNI_ARCH:-arm64}
  [[ -n ${DANTE_DPF_CNI_CACHE_IMAGE:-} ]] || return 3
  if dante_pull_cached_image "$DANTE_DPF_CNI_CACHE_IMAGE" "$platform"; then
    container=$(docker create --platform "$platform" "$DANTE_DPF_CNI_CACHE_IMAGE" /bin/true) || return 1
    docker cp "$container:/ovs" "$output/ovs" || { docker rm "$container" >/dev/null; return 1; }
    docker rm "$container" >/dev/null || return 1
    digest=$(sha256sum "$output/ovs") || return 1
    image=localhost/nico-local-ovs-cni:${digest:0:16}
    docker tag "$DANTE_DPF_CNI_CACHE_IMAGE" "$image" || return 1
    docker image save "$image" | gzip -1 >"$output/cni-image.tar.gz" || return 1
    id=$(bash "$DANTE_DPF_SOURCE/examples/nico-local-dpf/cni-image/archive-config-id.sh" "$output/cni-image.tar.gz") || return 1
    printf '%s\n' "$id" >"$output/cni-image.id"
    printf '%s\n' "$image" >"$output/cni-image.ref"
  else
    status=$?
    return "$status"
  fi
}

dante_dpf_publish_cni() {
  local output=$1 image
  [[ -n ${DANTE_DPF_CNI_CACHE_IMAGE:-} ]] || return 0
  [[ ${DANTE_DPF_RUNTIME_CACHE_PUBLISH:-true} != false ]] || return 0
  image=$(<"$output/cni-image.ref")
  docker load --input "$output/cni-image.tar.gz"
  dante_publish_cached_image "$image" "$DANTE_DPF_CNI_CACHE_IMAGE"
}

# Export with isolated anonymous pull credentials; the vendor bytes stay intact.
dante_dpf_export_stock_cni() (
  if [[ ${DANTE_DPF_CNI_SOURCE:-vendor} == public-v26.4.0 ]]; then
    DANTE_DPF_CNI_ARCH=${DANTE_DPF_CNI_ARCH:-arm64} bash "$DANTE_DPF_SOURCE/dante/build-native-cni.sh" "$1"
    exit $?
  fi
  local anonymous_config
  anonymous_config=$(mktemp -d) || return 1
  trap 'rm -rf -- "$anonymous_config"' EXIT
  DOCKER_CONFIG="$anonymous_config" bash "$DANTE_DPF_SOURCE/examples/nico-local-dpf/cni-image/export-stock.sh" "$1"
)
