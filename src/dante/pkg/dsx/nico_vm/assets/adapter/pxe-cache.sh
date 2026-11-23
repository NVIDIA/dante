#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

dante_dpf_native_platform() {
  case $(uname -m) in aarch64|arm64) echo linux/arm64 ;; x86_64|amd64) echo linux/amd64 ;; *) return 1 ;; esac
}

dante_dpf_is_staging_image() {
  [[ -n ${DANTE_DPF_REGISTRY:-} && $1 == "${DANTE_DPF_REGISTRY}/"* ]]
}

dante_dpf_pull_platform_image() {
  local image=$1 expected=$2 actual
  if dante_dpf_is_staging_image "$image"; then
    # Only the configured, anonymous HTTP staging registry gets this transport.
    # Keep Docker's persistent TLS policy and external registry auth unchanged.
    skopeo --override-os "${expected%%/*}" --override-arch "${expected#*/}" copy \
      --src-no-creds --src-tls-verify=false "docker://$image" "docker-daemon:$image" || return 1
  else
    docker pull --platform "$expected" "$image" || return 1
  fi
  actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image") || return 1
  [[ $actual == "$expected" ]] || { echo "DPF image $image has platform $actual; expected $expected" >&2; return 1; }
}

dante_dpf_push_image() {
  local image=$1
  if dante_dpf_is_staging_image "$image"; then
    skopeo copy --dest-no-creds --dest-tls-verify=false "docker-daemon:$image" "docker://$image"
  else
    docker push "$image"
  fi
}

# Tag an image that the staging registry already holds without exporting it
# from the Docker daemon. Returns 3 when either reference is another registry.
dante_dpf_copy_registry_image() {
  dante_dpf_is_staging_image "$1" && dante_dpf_is_staging_image "$2" || return 3
  skopeo copy --src-no-creds --src-tls-verify=false --dest-no-creds --dest-tls-verify=false \
    "docker://$1" "docker://$2" || return 1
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
    dante_dpf_copy_registry_image "$DANTE_DPF_STATIC_CACHE_REFERENCE" "$target"
    status=$?
    if [[ $status == 3 ]]; then
      dante_dpf_push_image "$target" || return 1
    elif [[ $status != 0 ]]; then
      return 1
    fi
    printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static %s\n' "$DANTE_DPF_STATIC_CACHE_REFERENCE"
    return 0
  else
    status=$?
    return "$status"
  fi
}

dante_dpf_publish_static() {
  [[ -n ${DANTE_DPF_STATIC_CACHE_REFERENCE:-} ]] || return 0
  [[ ${DANTE_DPF_RUNTIME_CACHE_PUBLISH:-true} != false ]] || return 0
  dante_dpf_pull_platform_image "$1" "linux/$2" || return 1
  dante_publish_cached_image "$1" "$DANTE_DPF_STATIC_CACHE_REFERENCE" || return 1
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static %s\n' "$DANTE_DPF_STATIC_CACHE_REFERENCE"
}


# The final image adds the stock BFB and the host image to the static image.
# Its selection metadata is written beside the runtime, so a restore needs the
# metadata saved by the build that published the same inputs.
dante_dpf_final_metadata() {
  printf '%s/pxe-final/%s\n' "${DANTE_DPF_CACHE:?}" "${DANTE_DPF_FINAL_CACHE_REFERENCE##*-inputs}"
}

dante_dpf_restore_final() {
  local target=$1 metadata=$2 saved
  [[ -n ${DANTE_DPF_FINAL_CACHE_REFERENCE:-} ]] || return 3
  saved=$(dante_dpf_final_metadata) || return 1
  [[ -f $saved/.complete ]] || return 3
  dante_registry_image_exists "$DANTE_DPF_FINAL_CACHE_REFERENCE" || return $?
  dante_dpf_copy_registry_image "$DANTE_DPF_FINAL_CACHE_REFERENCE" "$target" || return $?
  mkdir -p "$metadata" || return 1
  cp -a "$saved/install-images/." "$metadata/" || return 1
  printf '%s\n' "$target"
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-artifacts %s\n' "$DANTE_DPF_FINAL_CACHE_REFERENCE"
}

dante_dpf_save_final_metadata() {
  local metadata=$1 saved kind
  [[ -n ${DANTE_DPF_FINAL_CACHE_REFERENCE:-} ]] || return 0
  saved=$(dante_dpf_final_metadata) || return 1
  # An entry counts only once every file is in place: drop the marker of an
  # earlier save first, so a save that fails part way is not restored.
  rm -f "$saved/.complete" || return 1
  for kind in dpu host; do
    mkdir -p "$saved/install-images/$kind" || return 1
    cp "$metadata/$kind/top-hash" "$metadata/$kind/layer-sha256" "$saved/install-images/$kind/" || return 1
  done
  touch "$saved/.complete"
}

dante_dpf_publish_final() {
  [[ -n ${DANTE_DPF_FINAL_CACHE_REFERENCE:-} ]] || return 0
  [[ ${DANTE_DPF_RUNTIME_CACHE_PUBLISH:-false} == true ]] || return 0
  dante_dpf_pull_platform_image "$1" "$(dante_dpf_native_platform)" || return 1
  dante_publish_cached_image "$1" "$DANTE_DPF_FINAL_CACHE_REFERENCE" || return 1
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-artifacts %s\n' "$DANTE_DPF_FINAL_CACHE_REFERENCE"
}
