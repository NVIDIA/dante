#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Build both native variants from the same public DPF release source. The stock
# vendor image is ARM-only and cannot serve as an AMD64 executable image.
set -euo pipefail
[[ $# == 1 && -d $1 ]] || { echo 'usage: build-native-cni.sh EMPTY_OUTPUT_DIRECTORY' >&2; exit 2; }
output=$(realpath -- "$1")
architecture=${DANTE_DPF_CNI_ARCH:?Set the native CNI architecture}
case "$architecture" in
  amd64) mirror=http://archive.ubuntu.com/ubuntu/ ;;
  arm64) mirror=http://ports.ubuntu.com/ubuntu-ports/ ;;
  *) echo 'native CNI architecture must be amd64 or arm64' >&2; exit 2 ;;
esac
for file in cni-image.tar.gz cni-image.id cni-image.ref; do
  [[ ! -e $output/$file ]] || { echo "output already exists: $output/$file" >&2; exit 1; }
done

repository=https://github.com/NVIDIA/doca-platform.git
revision=8551df0d3ac4ed51a67d4a5148a7646493a30e10
base=nvcr.io/nvidia/doca/canonical@sha256:8d1456967406c8b5e927effc7ab0af2e86c961dc18f4154a041fb39615726f97
source_dir=$(mktemp -d "$output/source.XXXXXX")
git init -q "$source_dir"
git -C "$source_dir" fetch --depth 1 "$repository" "$revision"
git -C "$source_dir" checkout --detach FETCH_HEAD
[[ $(git -C "$source_dir" rev-parse HEAD) == "$revision" ]]
(
  cd "$source_dir/third_party/forked/ovs-cni"
  OVS_CNI_GIT_COMMIT="$revision" OVS_CNI_GIT_TREE_STATE=clean OVS_CNI_GIT_VERSION=v26.4.0 \
    bash hack/get_version.sh > .version
)

image=localhost/nico-local-ovs-cni-build:$revision-$architecture
anonymous_config=$(mktemp -d)
container=
cleanup() {
  [[ -z $container ]] || docker rm "$container" >/dev/null
  rm -rf -- "$anonymous_config"
}
trap cleanup EXIT
# The public NGC base rejects some organization-scoped credentials. Use the
# default native Docker builder with an isolated anonymous registry config.
docker --config "$anonymous_config" buildx build --builder default --load \
  --platform "linux/$architecture" --provenance=false \
  --build-arg builder_image=docker.io/library/golang:1.25.11 \
  --build-arg "ovs_cni_base_image=$base" --build-arg "goarch=$architecture" \
  --build-arg "ubuntu_mirror=$mirror" \
  --label "org.opencontainers.image.source=$repository" \
  --label "org.opencontainers.image.revision=$revision" \
  --label org.opencontainers.image.version=v26.4.0 \
  --file "$source_dir/Dockerfile.ovs-cni" --tag "$image" "$source_dir"
actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")
[[ $actual == "linux/$architecture" ]] || { echo "native CNI image has wrong platform: $actual" >&2; exit 1; }
container=$(docker create --platform "linux/$architecture" "$image" /bin/true)
for binary in ovs marker ovs-mirror-producer ovs-mirror-consumer; do
  docker cp "$container:/$binary" "$output/$binary"
done
docker rm "$container" >/dev/null
container=
python3 - "$output" "$architecture" <<'PY'
from pathlib import Path
import struct
import sys

root, architecture = Path(sys.argv[1]), sys.argv[2]
expected = 62 if architecture == "amd64" else 183
for name in ("ovs", "marker", "ovs-mirror-producer", "ovs-mirror-consumer"):
    with (root / name).open("rb") as stream:
        header = stream.read(20)
    if (len(header) != 20 or header[:6] != b"\x7fELF\x02\x01"
            or struct.unpack_from("<H", header, 18)[0] != expected):
        raise SystemExit(f"CNI binary {name} is not Linux {architecture}")
PY
digest=$(sha256sum "$output/ovs")
exported=localhost/nico-local-ovs-cni:${digest:0:16}
docker tag "$image" "$exported"
docker image save "$exported" | gzip -1 > "$output/cni-image.tar.gz"
id=$(bash "$DANTE_DPF_SOURCE/examples/nico-local-dpf/cni-image/archive-config-id.sh" "$output/cni-image.tar.gz")
printf '%s\n' "$id" > "$output/cni-image.id"
printf '%s\n' "$exported" > "$output/cni-image.ref"
printf 'Built native CNI from %s@%s for linux/%s\n' "$repository" "$revision" "$architecture"
