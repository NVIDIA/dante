#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
source_dir=${1:?Usage: run-vmctl-publication.sh SOURCE_DIRECTORY}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
: "${RUNNER_TEMP:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_RUN_ATTEMPT:?}" "${DSX_REPOSITORY:?}" "${DSX_BUNDLE_TAG:?}" "${DSX_VMCTL_ARCH:?}"
[[ $GITHUB_RUN_ID =~ ^[0-9]+$ && $GITHUB_RUN_ATTEMPT =~ ^[0-9]+$ ]] || exit 2
python3 "$script_dir/vmctl-artifacts.py" validate "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG"
[[ -f $source_dir/ci/vmctl-artifacts/prepare-sources.py ]] || {
  echo 'Selected source_ref has no vmctl artifact source preparer.' >&2; exit 1;
}
source_dir=$(cd -- "$source_dir" && pwd)
registry_key=${DSX_NVCR_KEY:-}
unset DSX_NVCR_KEY DSX_BUILD_SSH_KEY DSX_BUILD_KNOWN_HOSTS
unset NGC_PERSONAL_API_KEY NGC_CLI_API_KEY DANTE_NGC_API_KEY NGC_LAUNCHLAYER_API_KEY NGC_EXCHANGE_API_KEY
[[ -n $registry_key ]] || { echo 'Set the DSX_NVCR_KEY Actions secret before publishing vmctl artifacts.' >&2; exit 1; }
for tool in docker oras go python3; do command -v "$tool" >/dev/null || { echo "Required tool is missing: $tool" >&2; exit 1; }; done
run_dir="$RUNNER_TEMP/dante-vmctl-publication-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
mkdir -m 755 "$run_dir"
mkdir -m 755 "$run_dir/reports"
mkdir -m 700 "$run_dir/auth"
cleanup() {
  local result=$?
  trap - EXIT
  set +e
  # Preserve only sanitized reports; never upload registry credentials or state.
  if [[ -f $run_dir/build/reports/build.json ]]; then
    cp "$run_dir/build/reports/build.json" "$run_dir/reports/build.json"
  fi
  rm -rf -- "$run_dir/auth" "$run_dir/build"
  exit "$result"
}
trap cleanup EXIT
export DOCKER_CONFIG="$run_dir/auth/docker"
mkdir -m 700 "$DOCKER_CONFIG"
printf '%s\n' "$registry_key" | python3 "$script_dir/registry-retry.py" --stdin \
  docker login nvcr.io --username "\$oauthtoken" --password-stdin
unset registry_key
source_sha=$(git -C "$source_dir" rev-parse HEAD)
python3 - "$run_dir/reports/source.json" "$source_sha" "$DSX_BUNDLE_TAG" <<'PY'
import json, sys
from pathlib import Path
Path(sys.argv[1]).write_text(json.dumps({"publisher_commit": sys.argv[2], "bundle_tag": sys.argv[3]}, indent=2) + "\n")
PY
bash "$script_dir/build-vmctl.sh" "$source_dir" "$run_dir/build" "$DSX_REPOSITORY"

# The source builder publishes all device/helper packages. Package its matching
# executable too, using vmctl's directory format and immutable input identity.
vm="$run_dir/build/bin/vm"
state="$run_dir/build/state"
mkdir -m 755 "$run_dir/build/cli"
install -m 755 "$vm" "$run_dir/build/cli/vm"
install -m 755 "$run_dir/build/bin/vm-library" "$run_dir/build/cli/vm-library"
(
  cd "$state"
  key=$("$vm" --state-dir "$state" artifacts key --input "$run_dir/build/cli" --arg 'package=vmctl-cli')
  "$vm" --state-dir "$state" artifacts push --kind cli --key "$key" --directory "$run_dir/build/cli"
  printf '%s\n' "$key" > "$run_dir/build/reports/cli-key"
)
python3 "$script_dir/vmctl-artifacts.py" publish "$run_dir/build" "$DSX_REPOSITORY" \
  "$DSX_BUNDLE_TAG" "$source_sha" "$DOCKER_CONFIG/config.json" "$run_dir/reports/vmctl-$DSX_VMCTL_ARCH.json"
