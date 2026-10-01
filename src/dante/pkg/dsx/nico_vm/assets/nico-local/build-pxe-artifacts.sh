#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

if [ "$#" -ne 1 ]; then
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
fi

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
source_dir=$(CDPATH= cd -- "$1" && pwd)
vendor_source=${NICO_LOCAL_PXE_VENDOR_SOURCE:-$source_dir}
dpu_image=${NICO_LOCAL_DPU_OS_PATH:-$example_dir/dpu/output/dpu/dpu.qcow2}
artifact_image=${NICO_LOCAL_PXE_ARTIFACT_BUILD_IMAGE:-localhost:5000/nico/nico-local-pxe-artifacts:nico-local}
default_builder_base_image=docker.io/library/debian:trixie-slim
case "$(uname -m)" in
  aarch64|arm64)
    builder_arch=arm64
    ;;
  x86_64|amd64)
    builder_arch=amd64
    ;;
  *)
    echo "NICo PXE artifact building requires Linux amd64 or arm64" >&2
    exit 1
    ;;
esac
builder_base_image=${NICO_LOCAL_PXE_BUILDER_BASE_IMAGE:-$default_builder_base_image}
builder_image=${NICO_LOCAL_PXE_BUILDER_IMAGE:-nico-local-pxe-builder:nico-local-$builder_arch-trixie-v1}
artifact_base_image=${NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE:-}
[ -n "$artifact_base_image" ] || {
  echo "NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE is required" >&2
  exit 1
}
pxe_dpu_url=${NICO_LOCAL_PXE_DPU_URL:-http://192.168.49.202:8080/public/blobs/internal/aarch64/nico-local-dpu.qcow2}
mkosi_cache=${NICO_LOCAL_MKOSI_CACHE:-/var/tmp/nico-local-mkosi-cache-$(id -u)}

if [ ! -f "$vendor_source/pxe/ipxe/upstream/src/Makefile" ] ||
   [ ! -f "$vendor_source/pxe/mkosi/bin/mkosi" ]; then
  sibling_source=$(CDPATH= cd -- "$source_dir/.." && pwd)/infra-controller
  if [ -f "$sibling_source/pxe/ipxe/upstream/src/Makefile" ] &&
     [ -f "$sibling_source/pxe/mkosi/bin/mkosi" ]; then
    vendor_source=$sibling_source
    echo "using populated PXE vendor trees from $vendor_source"
  fi
fi

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  test -s "$dpu_image"
  docker pull "$artifact_base_image"
  DANTE_NICO_PXE_CACHE_SUFFIX=$(
    {
      sha256sum "$dpu_image" | awk '{print $1}'
      docker image inspect --format '{{.Id}}' "$artifact_base_image"
      git -C "$source_dir" rev-parse HEAD
      printf '%s\n' "$builder_arch" "$pxe_dpu_url" "${NICO_VM_ASSET_SHA256:?DANTE asset digest required for cached PXE images}"
      (cd "$example_dir" && find boot-artifacts -type f -exec sha256sum {} \; | LC_ALL=C sort)
    } | sha256sum | awk '{print substr($1,1,32)}'
  )
  export DANTE_NICO_PXE_CACHE_SUFFIX
fi
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-pxe-artifacts "linux/$builder_arch" "$artifact_image" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
work_dir=$(mktemp -d -p /tmp nico-local-pxe.XXXXXX)
prep_container=
artifact_container=
cleanup() {
  if [ -n "$artifact_container" ]; then
    docker rm -f "$artifact_container" >/dev/null 2>&1 || true
  fi
  if [ -n "$prep_container" ]; then
    docker rm -f "$prep_container" >/dev/null 2>&1 || true
  fi
  rm -rf -- "$work_dir"
}
trap cleanup EXIT

artifact_input_dir="$work_dir/artifact-input"
install -d -m 0755 "$artifact_input_dir"
artifact_container="nico-local-pxe-artifacts-$(id -u)-$$"
docker create --name "$artifact_container" "$artifact_base_image" >/dev/null
for artifact in scout.efi scout.squashfs carbide.efi carbide.root qcow-imager.efi; do
  docker cp "$artifact_container:/aarch64/$artifact" "$artifact_input_dir/$artifact"
done
docker rm "$artifact_container" >/dev/null
artifact_container=

for required in \
  "$example_dir/boot-artifacts/arm64.ipxe" \
  "$example_dir/boot-artifacts/dhcp.network" \
  "$source_dir/pxe/ipxe/local/settings.h" \
  "$source_dir/pxe/ipxe/local/general.h" \
  "$source_dir/pxe/ipxe/local/branding.h" \
  "$source_dir/pxe/ipxe/local/0001-efi-Add-TPM-measurement-API-via-TCG-v1-and-TCG-v2-EF.patch" \
  "$source_dir/pxe/ipxe/local/0003-efi-prevent-load-image-watchdog-timeout.patch" \
  "$artifact_input_dir/scout.efi" \
  "$artifact_input_dir/scout.squashfs" \
  "$artifact_input_dir/carbide.efi" \
  "$artifact_input_dir/carbide.root" \
  "$artifact_input_dir/qcow-imager.efi" \
  "$vendor_source/pxe/ipxe/upstream/src/Makefile" \
  "$vendor_source/pxe/mkosi/bin/mkosi" \
  "$example_dir/boot-artifacts/disk-imaging.sh" \
  "$example_dir/boot-artifacts/patch-scout-pxe-url.sh" \
  "$source_dir/pxe/mkosi.profiles/qcow-imager-aarch64/mkosi.extra/etc/systemd/system/disk-imaging.service" \
  "$dpu_image"; do
  [ -f "$required" ] || {
    echo "required PXE input is missing: $required" >&2
    exit 1
  }
done

ipxe_dir="$work_dir/ipxe"
install -d -m 0755 "$ipxe_dir"
cp -a "$vendor_source/pxe/ipxe/upstream/." "$ipxe_dir/"
cp "$source_dir"/pxe/ipxe/local/*.h "$ipxe_dir/src/config/local/"
for patch_file in \
  "$source_dir/pxe/ipxe/local/0001-efi-Add-TPM-measurement-API-via-TCG-v1-and-TCG-v2-EF.patch" \
  "$source_dir/pxe/ipxe/local/0003-efi-prevent-load-image-watchdog-timeout.patch"; do
  if patch --dry-run --reverse --forward -p1 -d "$ipxe_dir" -i "$patch_file" >/dev/null 2>&1; then
    continue
  fi
  patch --forward -p1 -d "$ipxe_dir" -i "$patch_file"
done

jobs=$(getconf _NPROCESSORS_ONLN 2>/dev/null || printf '2\n')
make -C "$ipxe_dir/src" -j "$jobs" \
  bin-arm64-efi/ipxe.efi \
  CROSS_COMPILE=aarch64-linux-gnu- \
  VERSION=nico-local \
  EMBED="$example_dir/boot-artifacts/arm64.ipxe" \
  DEBUG=tls

dpu_sha=$(sha256sum "$dpu_image" | awk '{print $1}')
install -d -m 0755 \
  "$work_dir/qcow-extra/opt/forge" \
  "$work_dir/qcow-extra/etc/systemd/network" \
  "$work_dir/qcow-output" \
  "$mkosi_cache"
awk -v image_url="$pxe_dpu_url" -v image_sha="$dpu_sha" '
  $0 == "image_url=NICO_LOCAL_IMAGE_URL" { print "image_url=" image_url; next }
  $0 == "image_sha=NICO_LOCAL_IMAGE_SHA256" { print "image_sha=" image_sha; next }
  { print }
' "$example_dir/boot-artifacts/disk-imaging.sh" >"$work_dir/qcow-extra/opt/forge/disk_imaging.sh"
chmod 0755 "$work_dir/qcow-extra/opt/forge/disk_imaging.sh"
install -m 0644 "$example_dir/boot-artifacts/dhcp.network" \
  "$work_dir/qcow-extra/etc/systemd/network/dhcp.network"
# The upstream profile already enables disk-imaging.service for this script.
# A second service would write the same disk concurrently.

NICO_LOCAL_PXE_BUILDER_IMAGE="$builder_image" \
NICO_LOCAL_PXE_BUILDER_BASE_IMAGE="$builder_base_image" \
  sh "$example_dir/build-pxe-builder.sh"

docker run --rm \
  --volume "$artifact_input_dir:/artifacts" \
  --volume "$example_dir/boot-artifacts/patch-scout-pxe-url.sh:/patch-scout-pxe-url.sh:ro" \
  --env "HOST_UID=$(id -u)" --env "HOST_GID=$(id -g)" \
  --entrypoint sh "$builder_image" -ec '
    sh /patch-scout-pxe-url.sh /artifacts/scout.efi /artifacts/scout-patched.efi
    mv /artifacts/scout-patched.efi /artifacts/scout.efi
    chown "$HOST_UID:$HOST_GID" /artifacts/scout.efi
  '

docker run --rm --privileged \
  --volume "$source_dir:/source:ro" \
  --volume "$vendor_source:/vendor:ro" \
  --volume "$work_dir:/work" \
  --volume "$mkosi_cache:/cache" \
  --volume /usr/share/keyrings/ubuntu-archive-keyring.gpg:/usr/share/keyrings/ubuntu-archive-keyring.gpg:ro \
  --volume /usr/share/keyrings/ubuntu-archive-removed-keys.gpg:/usr/share/keyrings/ubuntu-archive-removed-keys.gpg:ro \
  --workdir /source/pxe \
  --env "HOST_UID=$(id -u)" \
  --env "HOST_GID=$(id -g)" \
  --entrypoint sh \
  "$builder_image" \
  -ec '
    trap '\''chown -R "$HOST_UID:$HOST_GID" /work /cache 2>/dev/null || true'\'' EXIT
    /vendor/pxe/mkosi/bin/mkosi \
      --profile qcow-imager-aarch64 \
      --tools-tree= \
      --output-dir=/work/qcow-output \
      --package-cache-directory=/cache \
      --package=qemu-block-extra \
      --extra-tree=/work/qcow-extra \
      build
  '

context_dir="$work_dir/context"
install -d -m 0755 "$context_dir/aarch64"
CGO_ENABLED=0 GOOS=linux GOARCH="$builder_arch" \
  go build -trimpath -o "$context_dir/nico-local-tftpd" \
  "$example_dir/cmd/nico-local-tftpd/main.go"
install -m 0644 \
  "$ipxe_dir/src/bin-arm64-efi/ipxe.efi" \
  "$context_dir/aarch64/ipxe.efi"
install -m 0644 "$work_dir/qcow-output/qcow-imager.efi" \
  "$context_dir/aarch64/nico-local-dpu-imager.efi"
install -m 0644 "$artifact_input_dir/qcow-imager.efi" \
  "$context_dir/aarch64/qcow-imager.efi"
install -m 0644 "$artifact_input_dir/scout.efi" \
  "$context_dir/aarch64/scout.efi"
install -m 0644 "$artifact_input_dir/scout.squashfs" \
  "$context_dir/aarch64/scout.squashfs"
install -m 0644 "$artifact_input_dir/carbide.efi" \
  "$context_dir/aarch64/carbide.efi"
install -m 0644 "$artifact_input_dir/carbide.root" \
  "$context_dir/aarch64/carbide.root"
install -m 0644 "$dpu_image" "$context_dir/aarch64/nico-local-dpu.qcow2"

docker buildx build --platform "linux/$builder_arch" --push \
  --build-arg "ARTIFACT_BASE_IMAGE=$artifact_base_image" \
  --build-arg "DPU_IMAGE_SHA256=$dpu_sha" \
  --file "$example_dir/boot-artifacts/Dockerfile" \
  --tag "$artifact_image" "$context_dir"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-pxe-artifacts "$artifact_image" true
fi
trap - EXIT
cleanup
printf '%s\n' "$artifact_image"
