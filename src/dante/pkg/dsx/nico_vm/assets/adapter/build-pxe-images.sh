#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
mkdir -p "$DANTE_DPF_SOURCE"
cp -a "$DANTE_DPF_SNAPSHOT/." "$DANTE_DPF_SOURCE/"
python3 "$DANTE_DPF_SOURCE/dante/configure-pxe-cache.py" standalone "$DANTE_DPF_RUNTIME" "$DANTE_DPF_SOURCE"
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$DANTE_DPF_SOURCE/dante/pxe-cache.sh"
source "$DANTE_DPF_SOURCE/dante/helper-cache.sh"
VM_STATE_DIR=${VM_STATE_DIR:-$DANTE_DPF_RUNTIME/vm-state}
export VM_STATE_DIR
python3 "$DANTE_DPF_SOURCE/dante/configure-vm-cache.py" "$DANTE_DPF_SOURCE" "$VM_STATE_DIR" dpf
dante_dpf_prepare_pxe_builder "$NICO_LOCAL_PXE_BUILDER_IMAGE" "${NICO_LOCAL_PXE_BUILDER_BASE_IMAGE:-ubuntu:26.04}"
[[ ${DANTE_DPF_PXE_BUILDER_ONLY:-false} != true ]] || exit 0
test -x "$DANTE_DPF_SCOUT"
test -f "$DANTE_DPF_NICO_SOURCE/pxe/mkosi/bin/mkosi"
case $(uname -m) in aarch64|arm64) native_arch=arm64 ;; x86_64|amd64) native_arch=amd64 ;; *) exit 1 ;; esac
cd "$DANTE_DPF_SOURCE"
export GOFLAGS=-buildvcs=false CGO_ENABLED=0 GOOS=linux
lab=$DANTE_DPF_SOURCE/library/nico/lab
example=$DANTE_DPF_SOURCE/examples/nico-local-dpf
for binary in installer-media; do
  dante_vm_build_helper "$native_arch" "$DANTE_DPF_RUNTIME/bin/$binary" "$example/src/$binary"
done
for binary in firmware-installer host-firmware-installer; do
  dante_vm_build_helper arm64 "$DANTE_DPF_RUNTIME/boot-artifacts/$binary" "$example/src/$binary"
done
dante_vm_build_helper "$native_arch" "$DANTE_DPF_RUNTIME/bin/oci-append" "$lab/cmd/nico-local-oci-append/main.go"
dante_vm_build_helper "$native_arch" "$DANTE_DPF_RUNTIME/boot-artifacts/nico-local-tftpd" "$lab/cmd/nico-local-tftpd/main.go"
if [[ $native_arch == amd64 ]]; then
  : "${DANTE_DPF_HOST_PXE_IMAGE:?x86 DPF PXE requires an existing host boot-artifact image}"
  docker pull --platform linux/amd64 "$DANTE_DPF_HOST_PXE_IMAGE"
  container=$(docker create --platform linux/amd64 "$DANTE_DPF_HOST_PXE_IMAGE")
  trap 'docker rm "$container" >/dev/null' EXIT
  mkdir -p "$DANTE_DPF_RUNTIME/boot-artifacts/x86_64"
  for artifact in ipxe.efi scout.efi scout.squashfs; do
    docker cp "$container:/x86_64/$artifact" "$DANTE_DPF_RUNTIME/boot-artifacts/x86_64/$artifact"
  done
  docker rm "$container" >/dev/null
  trap - EXIT
fi
"$lab/build-pxe-artifacts.sh"
if [[ -n ${DANTE_DPF_DPU_VMI:-} ]]; then
  if [[ -n ${DANTE_DPF_HOST_VMI:-} ]]; then
    "$lab/publish-dpu-image.sh" "$DANTE_DPF_DPU_VMI" "$DANTE_DPF_HOST_VMI"
  else
    "$lab/publish-dpu-image.sh" "$DANTE_DPF_DPU_VMI"
  fi
fi
