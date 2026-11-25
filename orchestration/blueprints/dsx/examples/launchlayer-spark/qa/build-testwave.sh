#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

if [[ $# != 1 ]]; then
  echo "usage: bash $0 /path/to/testwave" >&2
  exit 2
fi
[[ $(uname -s) == Linux && $(uname -m) == aarch64 ]] || {
  echo 'Run on native ARM64 Linux.' >&2
  exit 1
}
source_dir=$(cd "$1" && pwd)
script_dir=$(cd "$(dirname "$0")" && pwd)
revision=bc0c051c6968bd61f210a96dd903fde35d10bb3e
tag=bc0c051c-arm-annotations
[[ $(git -C "$source_dir" rev-parse HEAD) == "$revision" ]] || {
  echo "Expected TestWave revision $revision; review the source patches before changing the pin." >&2
  exit 1
}
build_dir=$(mktemp -d)
trap 'rm -rf "$build_dir"' EXIT
# Archive the committed base so an earlier build or local edit cannot change
# the input silently. All changes needed by this profile are versioned here.
git -C "$source_dir" archive "$revision" | tar -xf - -C "$build_dir"
for patch_file in testwave-native-arm.patch testwave-workflow-annotations.patch; do
  patch --batch --fuzz=0 --directory "$build_dir" -p1 < "$script_dir/$patch_file"
done
for component in operator agent dashboard artifacts-uploader; do
  dockerfile="$build_dir/Dockerfile.$component"
  case "$component" in
    dashboard) dockerfile="$build_dir/dashboard/Dockerfile" ;;
    artifacts-uploader) dockerfile="$build_dir/sidecar/artifacts-uploader/Dockerfile" ;;
  esac
  image="localhost:5000/testwave-$component:$tag"
  docker build --platform linux/arm64 \
    --label "org.opencontainers.image.revision=$revision" \
    -f "$dockerfile" -t "$image" "$build_dir"
  [[ $(docker image inspect "$image" --format '{{.Architecture}}') == arm64 ]]
  docker save "$image" | microk8s ctr images import -
done
echo "PASS: TestWave ARM64 images built with workflow annotation propagation and imported as $tag"
