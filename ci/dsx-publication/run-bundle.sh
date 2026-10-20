#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
mode=${1:?Usage: run-bundle.sh reserve|finalize|recover SOURCE_OR_REPORT_DIRECTORY_OR_RUN_ID}
source_dir=${2:?Source directory, report directory or producer run ID required}
case "$mode" in reserve|finalize) ;; recover) [[ $source_dir =~ ^[1-9][0-9]*$ ]] || exit 2 ;; *) exit 2 ;; esac
: "${RUNNER_TEMP:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_RUN_ATTEMPT:?}" "${DSX_REPOSITORY:?}" "${DSX_BUNDLE_TAG:?}"
[[ $GITHUB_RUN_ID =~ ^[0-9]+$ && $GITHUB_RUN_ATTEMPT =~ ^[0-9]+$ ]] || exit 2
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
python3 "$script_dir/vmctl-artifacts.py" validate "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG"
registry_key=${DSX_NVCR_KEY:?Set the DSX_NVCR_KEY Actions secret}
unset DSX_NVCR_KEY NGC_PERSONAL_API_KEY NGC_CLI_API_KEY DANTE_NGC_API_KEY
run_dir="$RUNNER_TEMP/dante-bundle-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
mkdir -m 755 "$run_dir"
mkdir -m 755 "$run_dir/reports"
mkdir -m 700 "$run_dir/auth"
trap 'rm -rf -- "$run_dir/auth"' EXIT
authfile="$run_dir/auth/registry.json"
printf '%s\n' "$registry_key" | python3 "$script_dir/registry-retry.py" --stdin \
  oras login --registry-config "$authfile" nvcr.io --username "\$oauthtoken" --password-stdin
unset registry_key
source_sha=${DSX_SOURCE_SHA:-}
if [[ $mode == reserve ]]; then source_sha=$(git -C "$source_dir" rev-parse HEAD); fi
tooling_sha=$(git -C "$script_dir" rev-parse HEAD)
if [[ $mode == recover ]]; then
  python3 "$script_dir/recover-bundle.py" "$source_dir" "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG" \
    "$tooling_sha" "$authfile" "$run_dir/reports/bundle.json"
else
  if [[ $mode == finalize ]]; then
    python3 "$script_dir/multiarch-images.py" merge "$source_dir" "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG" "$source_sha" "$authfile"
  fi
  python3 "$script_dir/bundle.py" "$mode" "$source_dir" "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG" \
    "$source_sha" "$tooling_sha" "$authfile" "$run_dir/reports/bundle.json"
fi
if [[ $mode != reserve && -n ${GITHUB_STEP_SUMMARY:-} ]]; then
  printf 'Published verified DSX bundle: %s/dsx-bundles:%s\n' "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG" >> "$GITHUB_STEP_SUMMARY"
fi
