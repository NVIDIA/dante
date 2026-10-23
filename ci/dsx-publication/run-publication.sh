#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
mode=${1:?Usage: run-publication.sh images|charts|native|vm-images|private-images SOURCE_DIRECTORY}
source_dir=${2:?Publisher source directory is required}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
case "$mode:${DSX_WORKFLOW:-}" in
  images:images-inventory*|images:images-publish*|native:images-publish*|vm-images:images-publish-all|private-images:images-publish-all|charts:charts-inventory|charts:charts-publish) ;;
  *) echo 'Select a publication workflow for the requested artifact type.' >&2; exit 2 ;;
esac
: "${RUNNER_TEMP:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_RUN_ATTEMPT:?}" "${DSX_REPOSITORY:?}"
[[ $GITHUB_RUN_ID =~ ^[0-9]+$ && $GITHUB_RUN_ATTEMPT =~ ^[0-9]+$ ]] || exit 2
command_mode=$mode
[[ $mode != native && $mode != vm-images && $mode != private-images ]] || command_mode=images
if [[ $mode == private-images ]]; then
  # This tag identifies inventory reports only; this mode never publishes a bundle.
  export DSX_MULTIARCH=true DSX_BUNDLE_TAG=private-images
  export DSX_IMAGE_GROUPS=launch-layer,simulators,rms-tests
fi
if [[ $mode == images && -n ${DSX_BUNDLE_TAG:-} && ${DSX_MULTIARCH:-false} != true ]]; then
  echo 'Bundle image workers require DSX_MULTIARCH=true and a native DSX_IMAGE_PLATFORM.' >&2
  exit 2
fi
[[ -f $source_dir/src/dante/scripts/publish_dsx_$command_mode/main.go ]] || {
  echo "Selected source_ref has no publish_dsx_$command_mode command." >&2; exit 1;
}
source_dir=$(cd -- "$source_dir" && pwd)
# Every full image publication includes provisioned VM disks and their runtime.
# Validate required tools before publication. Native container disk access is
# checked only on a VM component cache miss, before actual provisioning.
if [[ $mode == vm-images || ( $mode == images && $DSX_WORKFLOW == images-publish-all && ${DSX_BUILD_VM_IMAGES:-true} == true ) ]]; then
  # shellcheck source=ci/dsx-publication/build-nico-vm-bundle.sh
  source "$script_dir/build-nico-vm-bundle.sh"
  DSX_VM_ACCELERATOR=$(preflight_nico_vm_images "$source_dir" "${DSX_VM_ACCELERATOR:-auto}" native)
  export DSX_VM_ACCELERATOR DSX_MIN_FREE_GIB=300
  [[ -f $source_dir/src/dante/scripts/build_dsx_bundle/main.go ]] || {
    echo 'Selected source_ref does not support the standalone DPF/VM bundle tasks.' >&2; exit 1;
  }
fi
run_dir="$RUNNER_TEMP/dante-publication-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
architecture=${DSX_IMAGE_PLATFORM:-linux/arm64}
architecture=${architecture#linux/}
[[ $architecture == arm64 || $architecture == amd64 ]] || { echo 'Unsupported image architecture.' >&2; exit 2; }
[[ $mode != native ]] || architecture=amd64
if [[ ${DSX_MULTIARCH:-false} == true || $mode == vm-images ]]; then run_dir+="-$mode-$architecture"; fi
# The BuildKit node identity must survive individual runs for its cache volume
# to be reusable. Scope it to the runner account, native worker and cache root.
builder="dante-publish-v1-$(id -u)-$mode-$architecture"
if [[ $command_mode == images && $DSX_WORKFLOW == images-publish* ]]; then
  cargo_cache_identity=$(python3 - "${DSX_CARGO_CACHE_ROOT:-/var/tmp/dante-cargo-cache-$(id -u)/v1}" <<'PY'
import hashlib, pathlib, sys
root = pathlib.Path(sys.argv[1])
if not root.is_absolute():
    raise SystemExit("DSX_CARGO_CACHE_ROOT must be an absolute persistent directory")
print(hashlib.sha256(str(root.resolve()).encode()).hexdigest()[:12])
PY
)
  builder+="-$cargo_cache_identity"
fi
# Source files must retain normal build permissions. Restrict authentication
# separately so container build users can still read copied source inputs.
mkdir -m 755 "$run_dir"
mkdir -m 755 "$run_dir/reports" "$run_dir/bin"
mkdir -m 700 "$run_dir/auth"
builder_created=false
cargo_cache_lock_fd=''
agent_started=false
if [[ $mode == vm-images || ( $mode == images && $DSX_WORKFLOW == images-publish-all && ${DSX_BUILD_VM_IMAGES:-true} == true ) ]]; then
  # Set the outer owner's value explicitly; the sourced build helper also
  # supports a standalone owner inside its own subshell.
  # shellcheck disable=SC2031
  export DANTE_VM_NATIVE_OWNER="dante-dsx-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT-$mode-$architecture"
else
  unset DANTE_VM_NATIVE_OWNER
fi

# Keep API and SSH keys out of compiler and dependency-install environments.
registry_key=${DSX_NVCR_KEY:-}
source_key=${DSX_BUILD_SSH_KEY:-}
known_hosts=${DSX_BUILD_KNOWN_HOSTS:-}
launchlayer_key=${NGC_LAUNCHLAYER_API_KEY:-}
exchange_key=${NGC_EXCHANGE_API_KEY:-}
unset DSX_NVCR_KEY DSX_BUILD_SSH_KEY DSX_BUILD_KNOWN_HOSTS
unset NGC_PERSONAL_API_KEY NGC_CLI_API_KEY DANTE_NGC_API_KEY
unset NGC_LAUNCHLAYER_API_KEY NGC_EXCHANGE_API_KEY

cleanup() {
  local result=$?
  trap - EXIT
  set +e
  if [[ -n ${DANTE_VM_NATIVE_OWNER:-} ]]; then
    cleanup_nico_native_containers || { [[ $result != 0 ]] || result=1; }
  fi
  # Only sanitized publisher reports are uploaded, never workspaces or auth.
  python3 - "$run_dir" <<'PY'
from pathlib import Path
import shutil, sys
root = Path(sys.argv[1])
for index, path in enumerate(sorted((root / "build").rglob("publication.json")), 1):
    shutil.copyfile(path, root / "reports" / f"profile-{index:02}.json")
PY
  if [[ $builder_created == true ]]; then
    docker buildx rm --keep-state "$builder" >/dev/null || { [[ $result != 0 ]] || result=1; }
  fi
  if [[ $agent_started == true ]]; then ssh-agent -k >/dev/null; fi
  rm -rf -- "$run_dir/auth"
  # Source build output can be hundreds of GiB. Keep reusable Docker caches;
  # remove only this run's disposable checkouts and artifacts.
  if [[ -d $run_dir/build ]]; then
    rm -rf -- "$run_dir/build" || sudo -n rm -rf -- "$run_dir/build"
  fi
  # Release only after the old worker and its run-local authentication are gone.
  if [[ -n ${cargo_cache_lock_fd:-} ]]; then
    flock -u "$cargo_cache_lock_fd"
    exec {cargo_cache_lock_fd}>&-
  fi
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

export DOCKER_CONFIG="$run_dir/auth/docker"
export HELM_REGISTRY_CONFIG="$run_dir/auth/helm-registry.json"
export BUILDX_CONFIG="$run_dir/auth/buildx"
mkdir -p "$DOCKER_CONFIG" "$BUILDX_CONFIG"
export DSX_TOOL_CACHE="$run_dir/bin/tool-cache"
install -m 700 "$script_dir/registry-retry.py" "$run_dir/bin/registry-retry.py"
if real_helm=$(command -v helm); then
  export DSX_REAL_HELM="$real_helm"
  install -m 700 "$script_dir/helm-ngc-retry.sh" "$run_dir/bin/helm"
fi

source_sha=$(git -C "$source_dir" rev-parse HEAD)
python3 - "$run_dir/reports/source.json" "$source_sha" "$DSX_WORKFLOW" "${DSX_BUNDLE_TAG:-}" <<'PY'
import json, sys
with open(sys.argv[1], "w") as stream:
    json.dump({"publisher_commit": sys.argv[2], "workflow": sys.argv[3], "bundle_tag": sys.argv[4]}, stream, indent=2)
PY
printf 'Publisher source: %s\nWorkflow: %s\n' "$source_sha" "$DSX_WORKFLOW"

# Private Git sources use strict host trust. Existing runner configuration
# remains usable when no source credential secret is set.
real_ssh=$(command -v ssh)
if [[ -n $source_key ]]; then
  eval "$(ssh-agent -s)" >/dev/null
  agent_started=true
  printf '%s\n' "$source_key" | ssh-add - >/dev/null 2>&1
fi
unset source_key
printf '%s\n' "$known_hosts" > "$run_dir/auth/known_hosts"
unset known_hosts
cat > "$run_dir/auth/ssh-config" <<EOF
Host *
  BatchMode yes
  StrictHostKeyChecking yes
  ConnectTimeout 30
  UserKnownHostsFile "$run_dir/auth/known_hosts" "$HOME/.ssh/known_hosts"
Include "$HOME/.ssh/config"
Include /etc/ssh/ssh_config
EOF
cat > "$run_dir/bin/ssh" <<'SH'
#!/usr/bin/env bash
exec python3 "$DSX_SSH_RETRY" "$DSX_REAL_SSH" -F "$DSX_SSH_CONFIG" "$@"
SH
chmod 700 "$run_dir/bin/ssh"
install -m 700 "$script_dir/source-ssh.py" "$run_dir/bin/source-ssh.py"
export DSX_REAL_SSH="$real_ssh" DSX_SSH_CONFIG="$run_dir/auth/ssh-config" DSX_SSH_RETRY="$run_dir/bin/source-ssh.py"
export PATH="$run_dir/bin:/usr/local/lib/dante-publication/bin:$PATH"
# Git must also use strict trust if the machine had a custom GIT_SSH_COMMAND.
printf -v GIT_SSH_COMMAND '%q' "$run_dir/bin/ssh"
export GIT_SSH_COMMAND

selected_groups=${DSX_IMAGE_GROUPS:-}
[[ $command_mode != charts ]] || selected_groups=${DSX_CHART_GROUPS:-}
workspace_options=()
if [[ ${DSX_MULTIARCH:-false} == true || $mode == vm-images ]]; then workspace_options+=(--single-platform); fi
if [[ $mode == private-images || ( $mode == images && -n ${DSX_BUNDLE_TAG:-} ) ]]; then workspace_options+=(--fail-fast); fi
python3 "$script_dir/prepare-workspace.py" "$command_mode" "$source_dir" "$run_dir" \
  "$DSX_WORKFLOW" "$DSX_REPOSITORY" --platform "${DSX_IMAGE_PLATFORM:-linux/arm64}" --builder "$builder" \
  --groups "$selected_groups" "${workspace_options[@]}"

publisher_build_flags=(-o "$run_dir/bin/publish")
publisher_options=()
adapter_options=()
if [[ $command_mode == images ]]; then
  # Keep the selected checkout intact while applying publication-tooling fixes
  # to the publisher binary, including support for large generated scripts.
  if [[ $mode == private-images || ( $mode == images && -n ${DSX_BUNDLE_TAG:-} ) ]]; then publisher_options+=(--fail-fast); fi
  if [[ $mode == images && -n ${DSX_BUNDLE_TAG:-} ]]; then adapter_options+=(--require-private-images); fi
  if [[ $mode == vm-images || ( $mode == images && $DSX_WORKFLOW == images-publish-all && ${DSX_BUILD_VM_IMAGES:-true} == true ) ]]; then
    adapter_options+=(--vm-images)
  fi
  python3 "$script_dir/prepare-publisher.py" "$source_dir" "$run_dir" "${publisher_options[@]}" "${adapter_options[@]}"
  publisher_build_flags+=(-overlay "$run_dir/publisher-overlay.json")
fi
(
  cd "$source_dir/src/dante"
  go build "${publisher_build_flags[@]}" "./scripts/publish_dsx_$command_mode"
)

if [[ $mode == private-images ]]; then
  python3 "$script_dir/multiarch-images.py" prepare "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG"
  python3 "$script_dir/private-images.py" prepare-manual "$run_dir" "$DSX_WORKFLOW"
elif [[ -n ${DSX_BUNDLE_TAG:-} && $mode == images ]]; then
  if [[ ${DSX_MULTIARCH:-false} == true ]]; then
    python3 "$script_dir/multiarch-images.py" prepare "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG"
  fi
  python3 "$script_dir/bundle-images.py" --prepare "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG"
fi

if [[ $command_mode == images && $DSX_WORKFLOW == images-publish* ]]; then
  [[ -n $registry_key ]] || { echo 'Set the DSX_NVCR_KEY Actions secret before publishing images.' >&2; exit 1; }
  [[ ${DSX_REPOSITORY%%/*} == nvcr.io ]] || {
    echo 'This workflow authenticates to nvcr.io; select an NGC destination.' >&2; exit 1;
  }
  printf '%s\n' "$registry_key" | python3 "$script_dir/registry-retry.py" --stdin \
    docker login nvcr.io --username "\$oauthtoken" --password-stdin
  if [[ $mode == images || $mode == vm-images ]]; then
    # NICo source builds and standalone DPF tasks pull private cached charts.
    # Keep Helm authenticated when public bases use anonymous Docker auth.
    printf '%s\n' "$registry_key" | helm registry login nvcr.io --username "\$oauthtoken" --password-stdin
  fi
  unset registry_key
  if [[ $mode == images && -n ${DSX_BUNDLE_TAG:-} ]]; then
    python3 "$script_dir/private-images.py" import "$run_dir" "$DOCKER_CONFIG/config.json"
  fi
  # Buck2 is installed from the selected private source only if a build misses.
  install -m 700 "$script_dir/buck2" "$run_dir/bin/buck2"
  # shellcheck source=ci/dsx-publication/prepare-builder.sh
  source "$script_dir/prepare-builder.sh"
  if [[ $mode == vm-images || ( $mode == images && ( -z $selected_groups || ,$selected_groups, == *,vm-support,* ) ) ]]; then
    prepare_vm_binary "$source_dir" "$run_dir"
  fi
  architecture=${DSX_IMAGE_PLATFORM:-linux/arm64}
  architecture=${architecture#linux/}
  [[ $mode != native ]] || architecture=amd64
  prepare_builder "$run_dir" "$builder" "$architecture"
  if [[ $mode == native || $mode == vm-images || -z $selected_groups ||
        ,$selected_groups, == *,nico,* || ,$selected_groups, == *,simulators,* ||
        ,$selected_groups, == *,rms-tests,* || ,$selected_groups, == *,vm-support,* ]]; then
    # A separate executable stays underneath the native-image cache wrapper.
    # Never overwrite the executable that DSX_REAL_DOCKER points to: doing so
    # would make that wrapper recursively invoke itself.
    export DANTE_CARGO_DOCKER DSX_REAL_DOCKER
    DANTE_CARGO_DOCKER=$(command -v docker)
    install -m 700 "$script_dir/../../src/dante/pkg/dsx/buildhost/assets/cargo-cache.py" "$run_dir/bin/cargo-cache.py"
    install -m 700 "$script_dir/../../src/dante/pkg/dsx/buildhost/assets/docker-cargo-cache.py" "$run_dir/bin/docker-cargo-cache"
    install -m 700 "$script_dir/../../src/dante/pkg/dsx/buildhost/assets/docker-cargo-cache.py" "$run_dir/bin/docker"
    DSX_REAL_DOCKER="$run_dir/bin/docker-cargo-cache"
  fi
  native_builder_image=''
  if [[ $mode == vm-images || ( $mode == images && $DSX_WORKFLOW == images-publish-all && ${DSX_BUILD_VM_IMAGES:-true} == true ) ]]; then
    python3 "$script_dir/prepare-native-builder.py" "$source_dir" "$DSX_REPOSITORY" "$run_dir/reports/native-builder.json" --architecture "${DSX_VM_ARCH:-$architecture}"
    native_builder_image=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["pinned_image"])' "$run_dir/reports/native-builder.json")
  fi
  if [[ $mode == images && $DSX_WORKFLOW != images-publish-rms-release && ${DSX_BUILD_NATIVE:-true} == true ]]; then
    : "${DSX_NATIVE_IMAGES:?Native amd64 image metadata is required}"
    python3 "$script_dir/docker-native-cache.py" --validate "$DSX_NATIVE_IMAGES" \
      "$source_sha" "$DSX_WORKFLOW" "$DSX_REPOSITORY"
    export DSX_REAL_DOCKER
    DSX_REAL_DOCKER=${DSX_REAL_DOCKER:-$(command -v docker)}
    export DSX_NATIVE_AUTHFILE="$DOCKER_CONFIG/config.json"
    install -m 700 "$script_dir/docker-native-cache.py" "$run_dir/bin/docker"
  fi
fi

if [[ $mode == vm-images ]]; then
  : "${DSX_IMAGES_REPORT:?The matching architecture image report is required}"
  python3 - "$DSX_IMAGES_REPORT" "$run_dir/reports/bundle-images.json" "$source_sha" "$DSX_REPOSITORY" "$DSX_BUNDLE_TAG" <<'PYREPORT'
import json, pathlib, sys
source, output, commit, repository, tag = sys.argv[1:]
report = json.loads(pathlib.Path(source).read_text())
if (report.get("complete") is not True or report.get("failures") or report.get("publisher_commit") != commit
        or report.get("repository") != repository or report.get("bundle_tag") != tag):
    raise SystemExit("VM image inputs must match the pinned publication identity")
pathlib.Path(output).write_text(json.dumps(report, sort_keys=True) + "\n")
PYREPORT
elif [[ $mode == native ]]; then
  python3 "$script_dir/native-images.py" "$source_dir" "$run_dir" "$DSX_REPOSITORY" "$DSX_WORKFLOW"
elif [[ $mode == charts ]]; then
  NGC_PERSONAL_API_KEY="$registry_key" \
    NGC_LAUNCHLAYER_API_KEY="$launchlayer_key" NGC_EXCHANGE_API_KEY="$exchange_key" \
    "$run_dir/bin/publish" --workspace "$run_dir" --config dante.yaml --workflow "$DSX_WORKFLOW"
  if [[ -n ${DSX_BUNDLE_TAG:-} ]]; then
    [[ $DSX_WORKFLOW == charts-inventory && -n $registry_key ]] || {
      echo 'Bundle charts require charts-inventory and DSX_NVCR_KEY.' >&2; exit 1;
    }
    printf '%s\n' "$registry_key" | helm registry login nvcr.io --username "\$oauthtoken" --password-stdin
    unset registry_key launchlayer_key exchange_key
    python3 "$script_dir/bundle-charts.py" "$run_dir" "${DSX_REPOSITORY#oci://}" "$DSX_BUNDLE_TAG"
  fi
else
  unset registry_key launchlayer_key exchange_key
  "$run_dir/bin/publish" --workspace "$run_dir" --config dante.yaml --workflow "$DSX_WORKFLOW" "${publisher_options[@]}"
  if [[ $mode == images && -n ${DSX_BUNDLE_TAG:-} ]]; then
    python3 "$script_dir/bundle-images.py" "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG" "$DOCKER_CONFIG/config.json"
  fi
fi

# The same full build sequence serves both the consolidated tagged bundle and
# the individual image workflow. Targeted publications remain independent.
if [[ $mode == vm-images || ( $mode == images && $DSX_WORKFLOW == images-publish-all && ${DSX_BUILD_VM_IMAGES:-true} == true ) ]]; then
  build_nico_vm_bundle "$source_dir" "$run_dir" "$DSX_REPOSITORY" "$builder" \
    "$DSX_VM_ACCELERATOR" "${DSX_BUNDLE_TAG:-}" "$native_builder_image"
fi
