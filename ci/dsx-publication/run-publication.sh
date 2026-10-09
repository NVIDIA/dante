#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
mode=${1:?Usage: run-publication.sh images|charts|native SOURCE_DIRECTORY}
source_dir=${2:?Publisher source directory is required}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
case "$mode:${DSX_WORKFLOW:-}" in
  images:images-inventory*|images:images-publish*|native:images-publish*|charts:charts-inventory|charts:charts-publish) ;;
  *) echo 'Select a publication workflow for the requested artifact type.' >&2; exit 2 ;;
esac
: "${RUNNER_TEMP:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_RUN_ATTEMPT:?}" "${DSX_REPOSITORY:?}"
[[ $GITHUB_RUN_ID =~ ^[0-9]+$ && $GITHUB_RUN_ATTEMPT =~ ^[0-9]+$ ]] || exit 2
command_mode=$mode
[[ $mode != native ]] || command_mode=images
[[ -f $source_dir/src/dante/scripts/publish_dsx_$command_mode/main.go ]] || {
  echo "Selected source_ref has no publish_dsx_$command_mode command." >&2; exit 1;
}
source_dir=$(cd -- "$source_dir" && pwd)
# Every full image publication includes provisioned VM disks and their runtime.
# Validate native provisioning before publishing containers. Full VM boots
# under TCG cannot fit the bundle publication budget on shared runners.
if [[ $mode == images && $DSX_WORKFLOW == images-publish-all ]]; then
  # shellcheck source=ci/dsx-publication/build-nico-vm-bundle.sh
  source "$script_dir/build-nico-vm-bundle.sh"
  DSX_VM_ACCELERATOR=$(preflight_nico_vm_images "$source_dir" "${DSX_VM_ACCELERATOR:-auto}" native)
  export DSX_VM_ACCELERATOR DSX_MIN_FREE_GIB=300
  [[ -f $source_dir/src/dante/scripts/build_dsx_bundle/main.go ]] || {
    echo 'Selected source_ref does not support the standalone DPF/VM bundle tasks.' >&2; exit 1;
  }
fi
run_dir="$RUNNER_TEMP/dante-publication-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
# Source files must retain normal build permissions. Restrict authentication
# separately so container build users can still read copied source inputs.
mkdir -m 755 "$run_dir"
mkdir -m 755 "$run_dir/reports" "$run_dir/bin"
mkdir -m 700 "$run_dir/auth"
builder="dante-publish-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
builder_created=false
agent_started=false
if [[ $mode == images && $DSX_WORKFLOW == images-publish-all ]]; then
  # Set the outer owner's value explicitly; the sourced build helper also
  # supports a standalone owner inside its own subshell.
  # shellcheck disable=SC2031
  export DANTE_VM_NATIVE_OWNER="dante-dsx-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT-images"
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
  if [[ $builder_created == true ]]; then docker buildx rm "$builder" >/dev/null; fi
  if [[ $agent_started == true ]]; then ssh-agent -k >/dev/null; fi
  rm -rf -- "$run_dir/auth"
  # Source build output can be hundreds of GiB. Keep reusable Docker caches;
  # remove only this run's disposable checkouts and artifacts.
  if [[ -d $run_dir/build ]]; then
    rm -rf -- "$run_dir/build" || sudo -n rm -rf -- "$run_dir/build"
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
exec "$DSX_REAL_SSH" -F "$DSX_SSH_CONFIG" "$@"
SH
chmod 700 "$run_dir/bin/ssh"
export DSX_REAL_SSH="$real_ssh" DSX_SSH_CONFIG="$run_dir/auth/ssh-config"
export PATH="$run_dir/bin:/usr/local/lib/dante-publication/bin:$PATH"
# Git must also use strict trust if the machine had a custom GIT_SSH_COMMAND.
printf -v GIT_SSH_COMMAND '%q' "$run_dir/bin/ssh"
export GIT_SSH_COMMAND

python3 "$script_dir/prepare-workspace.py" "$command_mode" "$source_dir" "$run_dir" \
  "$DSX_WORKFLOW" "$DSX_REPOSITORY" --platform "${DSX_IMAGE_PLATFORM:-linux/arm64}" --builder "$builder"

publisher_build_flags=(-o "$run_dir/bin/publish")
if [[ $command_mode == images ]]; then
  # Keep the selected checkout intact while applying publication-tooling fixes
  # to the publisher binary, including support for large generated scripts.
  python3 "$script_dir/prepare-publisher.py" "$source_dir" "$run_dir"
  publisher_build_flags+=(-overlay "$run_dir/publisher-overlay.json")
fi
(
  cd "$source_dir/src/dante"
  go build "${publisher_build_flags[@]}" "./scripts/publish_dsx_$command_mode"
)

if [[ -n ${DSX_BUNDLE_TAG:-} && $command_mode == images ]]; then
  python3 "$script_dir/bundle-images.py" --prepare "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG"
fi

if [[ $command_mode == images && $DSX_WORKFLOW == images-publish* ]]; then
  [[ -n $registry_key ]] || { echo 'Set the DSX_NVCR_KEY Actions secret before publishing images.' >&2; exit 1; }
  [[ ${DSX_REPOSITORY%%/*} == nvcr.io ]] || {
    echo 'This workflow authenticates to nvcr.io; select an NGC destination.' >&2; exit 1;
  }
  printf '%s\n' "$registry_key" | python3 "$script_dir/registry-retry.py" --stdin \
    docker login nvcr.io --username "\$oauthtoken" --password-stdin
  if [[ $mode == images ]]; then
    # NICo source builds and standalone DPF tasks pull private cached charts.
    # Keep Helm authenticated when public bases use anonymous Docker auth.
    printf '%s\n' "$registry_key" | helm registry login nvcr.io --username "\$oauthtoken" --password-stdin
  fi
  unset registry_key
  # Buck2 is installed from the selected private source only if a build misses.
  install -m 700 "$script_dir/buck2" "$run_dir/bin/buck2"
  # shellcheck source=ci/dsx-publication/prepare-builder.sh
  source "$script_dir/prepare-builder.sh"
  if [[ $mode == images ]]; then
    prepare_vm_binary "$source_dir" "$run_dir"
  fi
  architecture=arm64
  [[ $mode != native ]] || architecture=amd64
  prepare_builder "$run_dir" "$builder" "$architecture"
  native_builder_image=''
  if [[ $mode == images && $DSX_WORKFLOW == images-publish-all ]]; then
    python3 "$script_dir/prepare-native-builder.py" "$source_dir" "$DSX_REPOSITORY" "$run_dir/reports/native-builder.json"
    native_builder_image=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["pinned_image"])' "$run_dir/reports/native-builder.json")
    # Exercise the required container mount capability before publishing any
    # DSX images. Disk access uses libguestfs and needs neither host NBD nor KVM.
    docker run --rm --network none --privileged --label "io.dante.native-owner=$DANTE_VM_NATIVE_OWNER" \
      --entrypoint /bin/bash "$native_builder_image" -euc '
      test "$(uname -m)" = aarch64
      mount --make-rprivate /
      mount -t tmpfs tmpfs /tmp
      chroot / /bin/true
      guestfish --version
      qemu-img --version
      # A complete publication needs native bulk disk I/O to fit its budget.
      # mount owns an autoclearing loop device, including on cancellation.
      truncate -s 16M /tmp/native-loop-probe.img
      mkfs.ext4 -F -q /tmp/native-loop-probe.img
      mkdir /tmp/native-loop-probe
      mount -o loop /tmp/native-loop-probe.img /tmp/native-loop-probe || {
        echo "This runner cannot mount native VM disks; select an ARM64 runner with privileged loop-device support." >&2
        exit 1
      }
      umount /tmp/native-loop-probe
    '
  fi
  if [[ $mode == images && $DSX_WORKFLOW != images-publish-rms-release ]]; then
    : "${DSX_NATIVE_IMAGES:?Native amd64 image metadata is required}"
    python3 "$script_dir/docker-native-cache.py" --validate "$DSX_NATIVE_IMAGES" \
      "$source_sha" "$DSX_WORKFLOW" "$DSX_REPOSITORY"
    export DSX_REAL_DOCKER
    DSX_REAL_DOCKER=$(command -v docker)
    export DSX_NATIVE_AUTHFILE="$DOCKER_CONFIG/config.json"
    install -m 700 "$script_dir/docker-native-cache.py" "$run_dir/bin/docker"
  fi
fi

if [[ $mode == native ]]; then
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
  "$run_dir/bin/publish" --workspace "$run_dir" --config dante.yaml --workflow "$DSX_WORKFLOW"
  if [[ -n ${DSX_BUNDLE_TAG:-} ]]; then
    python3 "$script_dir/bundle-images.py" "$run_dir" "$DSX_WORKFLOW" "$DSX_BUNDLE_TAG" "$DOCKER_CONFIG/config.json"
  fi
fi

# The same full build sequence serves both the consolidated tagged bundle and
# the individual image workflow. Targeted publications remain independent.
if [[ $mode == images && $DSX_WORKFLOW == images-publish-all ]]; then
  build_nico_vm_bundle "$source_dir" "$run_dir" "$DSX_REPOSITORY" "$builder" \
    "$DSX_VM_ACCELERATOR" "${DSX_BUNDLE_TAG:-}" "$native_builder_image"
fi
