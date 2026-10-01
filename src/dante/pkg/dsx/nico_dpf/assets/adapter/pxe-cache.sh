#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

dante_dpf_native_platform() {
  case $(uname -m) in aarch64|arm64) echo linux/arm64 ;; x86_64|amd64) echo linux/amd64 ;; *) return 1 ;; esac
}

dante_dpf_pull_platform_image() {
  local image=$1 expected=$2 actual
  docker pull --platform "$expected" "$image" || return 1
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image") || return 1
  [[ $actual == "$expected" ]] || { echo "DPF image $image has platform $actual; expected $expected" >&2; return 1; }
}

dante_dpf_prepare_pxe_builder() {
  local builder_image=$1 builder_base_image=$2 status platform
  [[ ${DANTE_DPF_PREPARED_PXE_BUILDER:-} != "$builder_image" ]] || return 0
  platform=$(dante_dpf_native_platform) || return 1
  if [[ -n ${DANTE_DPF_PXE_BUILDER_CACHE_IMAGE:-} ]]; then
    if dante_pull_cached_image "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE" "$platform" "$builder_image"; then
      printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-builder %s\n' "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE"
      DANTE_DPF_PREPARED_PXE_BUILDER=$builder_image
      return 0
    else
      status=$?
      [[ $status == 3 ]] || return "$status"
    fi
  fi
  # The package recipe is extracted from the checked pinned source, without its
  # permissive local-image or failed-registry-pull fallback branches.
  dante_dpf_pull_platform_image "$builder_base_image" "$platform" || return 1
  builder_image="$builder_image" builder_base_image="$builder_base_image" bash "$DANTE_DPF_SOURCE/dante/pxe-builder-source.sh" || return 1
  if [[ -n ${DANTE_DPF_PXE_BUILDER_CACHE_IMAGE:-} ]]; then
    dante_publish_cached_image "$builder_image" "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE" || return 1
    printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-builder %s\n' "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE"
  fi
  DANTE_DPF_PREPARED_PXE_BUILDER=$builder_image
}

dante_dpf_input_digest() {
  python3 "$DANTE_DPF_SOURCE/dante/pxe-input-digest.py" "$@"
}

dante_dpf_restore_static() {
  local target=$1 base=$2 source_dir=$3 assets=$4 arch=$5 status base_id digest
  dante_dpf_prepare_pxe_builder "$builder_image" "$builder_base_image" || return 1
  [[ -n ${DANTE_DPF_PXE_STATIC_CACHE_IMAGE:-} ]] || return 3
  dante_dpf_pull_platform_image "$base" "linux/$arch" || return 1
  base_id=$(docker image inspect --format '{{.Id}}' "$base") || return 1
  digest=$(dante_dpf_input_digest static "$base_id" "$source_dir" "$assets" "${DANTE_DPF_SCOUT:?}") || return 1
  DANTE_DPF_STATIC_CACHE_REFERENCE=${DANTE_DPF_PXE_STATIC_CACHE_IMAGE}-inputs${digest}
  if dante_pull_cached_image "$DANTE_DPF_STATIC_CACHE_REFERENCE" "linux/$arch" "$target"; then
    docker push "$target" || return 1
    printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static %s\n' "$DANTE_DPF_STATIC_CACHE_REFERENCE"
    return 0
  else
    status=$?
    return "$status"
  fi
}

dante_dpf_publish_static() {
  [[ -n ${DANTE_DPF_STATIC_CACHE_REFERENCE:-} ]] || return 0
  dante_dpf_pull_platform_image "$1" "linux/$2" || return 1
  dante_publish_cached_image "$1" "$DANTE_DPF_STATIC_CACHE_REFERENCE" || return 1
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static %s\n' "$DANTE_DPF_STATIC_CACHE_REFERENCE"
}

dante_dpf_restore_final() {
  [[ -n ${DANTE_DPF_PXE_FINAL_CACHE_IMAGE:-} && $1 != - ]] || return 3
  local platform base_id digest status container
  platform=$(dante_dpf_native_platform) || return 1
  dante_dpf_pull_platform_image "$artifact_base_image" "$platform" || return 1
  base_id=$(docker image inspect --format '{{.Id}}' "$artifact_base_image") || return 1
  digest=$(dante_dpf_input_digest final "$base_id" "$dpu_image_as_bfb" "$@") || return 1
  DANTE_DPF_FINAL_CACHE_REFERENCE=${DANTE_DPF_PXE_FINAL_CACHE_IMAGE}-inputs${digest}
  if dante_pull_cached_image "$DANTE_DPF_FINAL_CACHE_REFERENCE" "$platform" "$artifact_image"; then
    docker push "$artifact_image" || return 1
    container=$(docker create "$artifact_image" /bin/true) || return 1
    # The runtime consumes these sidecars even when the OCI image is cached.
    for name in dpu host; do
      [[ $name != host || $# == 2 ]] || continue
      [[ $name != dpu || $dpu_image_as_bfb == true ]] || continue
      mkdir -p "$metadata_root/$name" || return 1
      for file in top-hash layer-sha256; do
        docker cp "$container:/$name-image/$file" "$metadata_root/$name/$file" || { docker rm "$container" >/dev/null; return 1; }
      done
    done
    docker rm "$container" >/dev/null || return 1
    printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-artifacts %s\n' "$DANTE_DPF_FINAL_CACHE_REFERENCE"
    return 0
  else
    status=$?
    return "$status"
  fi
}

dante_dpf_publish_final() {
  [[ -n ${DANTE_DPF_FINAL_CACHE_REFERENCE:-} ]] || return 0
  dante_dpf_pull_platform_image "$1" "$(dante_dpf_native_platform)" || return 1
  dante_publish_cached_image "$1" "$DANTE_DPF_FINAL_CACHE_REFERENCE" || return 1
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-artifacts %s\n' "$DANTE_DPF_FINAL_CACHE_REFERENCE"
}
