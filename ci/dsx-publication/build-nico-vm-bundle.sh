#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Native provisioning runs matching guest packages on the runner CPU. Packer owns
# recipe evaluation and vmctl owns cache identities and parent relationships.
set -euo pipefail

cleanup_nico_native_containers() {
  [[ -n ${DANTE_VM_NATIVE_OWNER:-} ]] || return 0
  # vmctl may SIGKILL the Packer process group. The host publisher therefore
  # owns a second cleanup path independent of the native executor's finally.
  python3 - "$DANTE_VM_NATIVE_OWNER" <<'PY'
import re, subprocess, sys
owner = sys.argv[1]
if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", owner):
    raise SystemExit("Invalid native builder cleanup owner")
try:
    listed = subprocess.run(["docker", "ps", "--all", "--quiet", "--filter", "label=io.dante.native-owner=" + owner],
                            capture_output=True, text=True, check=True, timeout=2)
    containers = listed.stdout.split()
    if any(not re.fullmatch(r"[a-f0-9]{12,64}", value) for value in containers):
        raise ValueError("Invalid native container identity")
    if containers:
        try:
            subprocess.run(["docker", "stop", "--time", "1", *containers], stdout=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL, check=False, timeout=3)
        except subprocess.TimeoutExpired:
            pass
        removed = subprocess.run(["docker", "rm", "--force", *containers], stdout=subprocess.DEVNULL,
                                 stderr=subprocess.DEVNULL, check=False, timeout=3)
        if removed.returncode:
            # --rm containers may have disappeared during graceful stop or
            # another parent cleanup. Confirm absence rather than failing it.
            remaining = subprocess.run(["docker", "ps", "--all", "--quiet", "--filter", "label=io.dante.native-owner=" + owner],
                                       capture_output=True, text=True, check=True, timeout=2)
            if remaining.stdout.strip():
                raise ValueError("Native containers remain after removal")
except (OSError, ValueError, subprocess.SubprocessError):
    raise SystemExit("Could not finish bounded native container cleanup") from None
PY
}

preflight_nico_vm_images() {
  local source_dir=$1 policy=${2:-auto} provisioner=${3:-packer} selected architecture=${DSX_VM_ARCH:-arm64} machine
  case $architecture in arm64) machine=aarch64 ;; amd64) machine=x86_64 ;; *) return 1 ;; esac
  [[ $(uname -s) == Linux && $(uname -m) == "$machine" && $(id -u) != 0 ]] || {
    echo 'The NICo VM image profile requires a non-root matching native Linux runner.' >&2; return 1;
  }
  for tool in packer qemu-system-aarch64 qemu-img aarch64-linux-gnu-gcc xorriso flock; do
    command -v "$tool" >/dev/null || { echo "Missing VM image build tool: $tool" >&2; return 1; }
  done
  [[ -r /usr/share/qemu-efi-aarch64/QEMU_EFI.fd ]] || {
    echo 'Install qemu-efi-aarch64 before building the VM images.' >&2; return 1;
  }
  if [[ $architecture == amd64 ]]; then
    for tool in qemu-system-x86_64 x86_64-linux-gnu-gcc; do
      command -v "$tool" >/dev/null || { echo "Missing AMD64 VM image build tool: $tool" >&2; return 1; }
    done
    [[ -r /usr/share/ovmf/OVMF.fd ]] || {
      echo 'Install ovmf before building the AMD64 VM images.' >&2; return 1;
    }
  fi
  if [[ $provisioner == native ]]; then
    python3 -c 'import hcl2' || { echo 'Native image recipes require python-hcl2==7.3.1.' >&2; return 1; }
    [[ -f $source_dir/src/dante/pkg/dsx/nico_vm/assets/adapter/native-image-builder.py ]] || {
      echo 'Select a source_ref with native VM provisioning support.' >&2; return 1;
    }
    command -v docker >/dev/null || return 1
    printf 'VM image provisioner: native host architecture (no guest CPU emulation)\n' >&2
    # Stable transport-only recipe values; the native backend ignores them.
    printf 'tcg\n'
    return
  fi
  selected=$(python3 "$source_dir/src/dante/pkg/dsx/nico_vm/assets/adapter/image-build-accelerator.py" "$policy") || return $?
  printf 'VM image accelerator: %s (requested %s)\n' "$selected" "$policy" >&2
  printf '%s\n' "$selected"
}

preflight_native_vm_container() {
  local image=$1 architecture=${DSX_VM_ARCH:-arm64}
  # Run only when provisioning is required. A verified component-cache hit
  # needs registry access, without any guest-disk mounting capability.
  docker run --rm --network none --privileged --label "io.dante.native-owner=$DANTE_VM_NATIVE_OWNER" \
    --env "DANTE_NATIVE_ARCH=$architecture" --entrypoint /bin/bash "$image" -euc '
    case "$DANTE_NATIVE_ARCH:$(uname -m)" in arm64:aarch64|amd64:x86_64) ;; *) exit 1 ;; esac
    mount --make-rprivate /
    mount -t tmpfs tmpfs /tmp
    chroot / /bin/true
    guestfish --version
    qemu-img --version
    # mount owns an autoclearing loop device, including on cancellation.
    truncate -s 16M /tmp/native-loop-probe.img
    mkfs.ext4 -F -q /tmp/native-loop-probe.img
    mkdir /tmp/native-loop-probe
    mount -o loop /tmp/native-loop-probe.img /tmp/native-loop-probe || {
      echo "This runner cannot mount native VM disks; select a native runner with privileged loop-device support." >&2
      exit 1
    }
    umount /tmp/native-loop-probe
  '
}

build_nico_vm_bundle() (
  local nico_source_dir=$1 nico_run_dir=$2 nico_repository=$3 nico_builder=$4 nico_accelerator=$5 nico_tag=${6:-} nico_native_builder=${7:-}
  local nico_script_dir nico_daemon_pid='' nico_log_pid='' nico_runtime_dir='' nico_result nico_attempt nico_bundle_checkout nico_cache_status
  local DANTE_VM_NATIVE_OWNER=${DANTE_VM_NATIVE_OWNER:-}
  local -a nico_bundle_source
  if [[ -n $nico_native_builder ]]; then
    export DANTE_VM_NATIVE_OWNER=${DANTE_VM_NATIVE_OWNER:-dante-native-$$-$RANDOM}
  fi
  nico_script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
  python3 "$nico_script_dir/prepare-bundle.py" "$nico_source_dir" "$nico_run_dir" "$nico_repository" "$nico_builder" \
    --accelerator "$nico_accelerator" --bundle-tag "$nico_tag" --native-builder-image "$nico_native_builder" --architecture "${DSX_VM_ARCH:-arm64}" > "$nico_run_dir/bundle-source.txt"
  mapfile -t nico_bundle_source < "$nico_run_dir/bundle-source.txt"
  if [[ -n $nico_tag && -n $nico_native_builder ]]; then
    if python3 "$nico_script_dir/vm-component-cache.py" restore "$nico_source_dir" "$nico_run_dir" "$nico_repository" "$nico_tag" "$DOCKER_CONFIG/config.json"; then
      return 0
    else
      nico_cache_status=$?
      [[ $nico_cache_status == 3 ]] || return "$nico_cache_status"
    fi
  fi
  nico_bundle_checkout="$nico_run_dir/build/bundle/source"
  mkdir -p "$nico_bundle_checkout"
  git -C "$nico_bundle_checkout" init
  git -C "$nico_bundle_checkout" remote add origin "${nico_bundle_source[0]}"
  git -C "$nico_bundle_checkout" fetch --depth 1 origin "${nico_bundle_source[1]}"
  git -C "$nico_bundle_checkout" checkout --detach FETCH_HEAD
  git -C "$nico_bundle_checkout" submodule update --init --recursive
  if [[ -n $nico_tag ]]; then
    python3 "$nico_script_dir/stage-vm-inputs.py" "$nico_run_dir" "$nico_repository" "$nico_tag" "$DOCKER_CONFIG/config.json"
  fi
  (
    cd "$nico_source_dir/src/dante"
    # The VM adapter is embedded separately from the image publisher. Carry the
    # same reviewed overlay into this executable when source_ref is pinned.
    go build -overlay "$nico_run_dir/publisher-overlay.json" -o "$nico_run_dir/bin/build-bundle" ./scripts/build_dsx_bundle
  )
  # Called by EXIT trap; test_vm_bundle_job.py verifies success/failure cleanup.
  # shellcheck disable=SC2317,SC2329
  cleanup_vm_builder() {
    nico_result=$?
    trap - EXIT
    if [[ -n $nico_daemon_pid ]]; then
      kill -TERM "$nico_daemon_pid" 2>/dev/null || true
    fi
    cleanup_nico_native_containers || {
      echo 'Native container cleanup failed; inspect the Docker owner label for this run.' >&2
      [[ $nico_result != 0 ]] || nico_result=1
    }
    if [[ -n $nico_daemon_pid ]]; then
      for ((nico_attempt=0; nico_attempt<50; nico_attempt++)); do
        kill -0 "$nico_daemon_pid" 2>/dev/null || break
        sleep 0.1
      done
      kill -KILL "$nico_daemon_pid" 2>/dev/null || true
      wait "$nico_daemon_pid" 2>/dev/null || true
    fi
    if [[ -n $nico_log_pid ]]; then
      kill -TERM "$nico_log_pid" 2>/dev/null || true
      wait "$nico_log_pid" 2>/dev/null || true
    fi
    [[ -z $nico_runtime_dir ]] || rm -rf -- "$nico_runtime_dir"
    exit "$nico_result"
  }
  trap cleanup_vm_builder EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if [[ -n $nico_native_builder ]]; then
    preflight_native_vm_container "$nico_native_builder"
  fi
  # Keep the Unix socket under its 108-byte limit and isolate this job from any
  # operator-owned daemon. The outer publisher removes the disposable config.
  nico_runtime_dir=$(mktemp -d "${RUNNER_TEMP:?}/dsvm.XXXXXXXX")
  export XDG_RUNTIME_DIR="$nico_runtime_dir"
  export XDG_CONFIG_HOME="$nico_run_dir/build/bundle/config" XDG_STATE_HOME="$nico_run_dir/build/bundle/user-state"
  mkdir -p "$XDG_CONFIG_HOME" "$XDG_STATE_HOME"
  chmod 700 "$XDG_CONFIG_HOME" "$XDG_STATE_HOME"
  "$nico_run_dir/bin/vm" daemon --command-only > "$nico_run_dir/reports/vm-builder-daemon.log" 2>&1 &
  nico_daemon_pid=$!
  tail -n +1 -f "$nico_run_dir/reports/vm-builder-daemon.log" &
  nico_log_pid=$!
  for ((nico_attempt=0; nico_attempt<100; nico_attempt++)); do
    [[ ! -S $XDG_RUNTIME_DIR/vm/daemon.sock ]] || break
    kill -0 "$nico_daemon_pid" 2>/dev/null || { cat "$nico_run_dir/reports/vm-builder-daemon.log" >&2; exit 1; }
    sleep 0.1
  done
  [[ -S $XDG_RUNTIME_DIR/vm/daemon.sock ]] || { echo 'Private VM build daemon did not start.' >&2; exit 1; }
  "$nico_run_dir/bin/build-bundle" --config "$nico_run_dir/bundle.yaml" --report "$nico_run_dir/reports/build-bundle.json"
  if [[ -n $nico_tag ]]; then
    python3 "$nico_script_dir/publish-vm-runtime.py" "$nico_run_dir" "$nico_repository" "$nico_tag" "$DOCKER_CONFIG/config.json"
    if [[ -n $nico_native_builder ]]; then
      python3 "$nico_script_dir/vm-component-cache.py" store "$nico_source_dir" "$nico_run_dir" "$nico_repository" "$nico_tag" "$DOCKER_CONFIG/config.json"
    fi
  fi
)

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  build_nico_vm_bundle "$@"
fi
