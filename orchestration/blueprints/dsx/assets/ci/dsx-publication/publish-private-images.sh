#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x

if [[ $# != 2 ]]; then
  echo 'Usage: publish-private-images.sh SOURCE_DIRECTORY NGC_REPOSITORY' >&2
  exit 2
fi
source_dir=$1
repository=$2
case "$(uname -s)/$(uname -m)" in
  Linux/x86_64) architecture=amd64 ;;
  Linux/aarch64) architecture=arm64 ;;
  *) echo 'Private image publication requires a native Linux AMD64 or ARM64 host.' >&2; exit 2 ;;
esac
[[ -n ${DSX_NVCR_KEY:-} ]] || { echo 'Set DSX_NVCR_KEY before publishing private images.' >&2; exit 2; }
[[ $repository =~ ^nvcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*$ ]] || {
  echo 'NGC_REPOSITORY must be an nvcr.io organization/team repository.' >&2; exit 2;
}
[[ -f $source_dir/src/dante/scripts/publish_dsx_images/main.go ]] || {
  echo 'SOURCE_DIRECTORY must contain the Dante image publisher.' >&2; exit 2;
}
source_dir=$(cd -- "$source_dir" && pwd)
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)

# Keep each manual invocation separate from Actions and other manual runs.
export RUNNER_TEMP
RUNNER_TEMP=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/dante-private-images.XXXXXX")
GITHUB_RUN_ID="$(date +%s)$$"
export GITHUB_RUN_ID GITHUB_RUN_ATTEMPT=1
export DSX_REPOSITORY="$repository" DSX_WORKFLOW=images-publish-all
export DSX_IMAGE_GROUPS=launch-layer,simulators,rms-tests
export DSX_IMAGE_PLATFORM="linux/$architecture" DSX_MULTIARCH=true
export DSX_BUILD_NATIVE=false DSX_BUILD_VM_IMAGES=false
# This selects private inventory preparation; it never names a full bundle.
export DSX_BUNDLE_TAG=private-images
reports="$RUNNER_TEMP/dante-publication-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT-private-images-$architecture/reports"
report_location() {
  local status=$?
  printf 'Private image reports retained at: %s\n' "$reports"
  exit "$status"
}
trap report_location EXIT
bash "$script_dir/run-publication.sh" private-images "$source_dir"
