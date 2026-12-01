#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
: "${UBUNTU_IMAGE:?Ubuntu 24.04 ARM64 digest}" "${BASE_SNAP:?}" "${BASE_REVISION:?}" "${MICROK8S_REVISION:?}" "${APT_SNAPSHOT:?Ubuntu snapshot timestamp}"
[[ "$UBUNTU_IMAGE" =~ @sha256:[a-f0-9]{64}$ && "$APT_SNAPSHOT" =~ ^[0-9]{8}T[0-9]{6}Z$ ]]
[[ "$BASE_SNAP" =~ ^core[0-9]+$ && "$BASE_REVISION" =~ ^[0-9]+$ && "$MICROK8S_REVISION" =~ ^[0-9]+$ ]]
temp=$(mktemp -d)
container=
cleanup(){ if [[ -n "$container" ]]; then docker rm -v "$container" >/dev/null; fi; rm -rf -- "$temp"; }
trap cleanup EXIT
docker build --platform linux/arm64 --iidfile "$temp/image" --build-arg UBUNTU_IMAGE --build-arg BASE_SNAP --build-arg BASE_REVISION --build-arg MICROK8S_REVISION --build-arg APT_SNAPSHOT "$(dirname "$0")"
container=$(docker create --platform linux/arm64 "$(cat "$temp/image")")
docker export "$container" | gzip -1 >"$temp/rootfs.tar.gz"
cat >"$temp/metadata.yaml" <<META
architecture: aarch64
creation_date: $(date +%s)
properties:
  os: Ubuntu
  release: noble
  dsx.management.schema: "1"
  dsx.management.snap: "$MICROK8S_REVISION"
  dsx.management.build: "${DSX_BUILD_ALIAS:-}"
META
tar -C "$temp" -czf "$temp/meta.tar.gz" metadata.yaml
args=()
if [[ -n "${DSX_BUILD_ALIAS:-}" ]]; then args+=(--alias "$DSX_BUILD_ALIAS"); fi
incus --project default image import "$temp/meta.tar.gz" "$temp/rootfs.tar.gz" "${args[@]}"
