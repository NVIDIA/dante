#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Import the vmctl images that dsx-site.sh resolved from its artifact catalog (stage dante_topology_images). Each
# catalog artifact is a tar of image.tar.gz (a vmctl image archive) and ssh_host_ed25519_key.pub (the image's host
# key, which the guests' known_hosts entries pin). With csc_host_os: nvke the list also names nvke, csc-host's NVKE
# node image.
set -Eeuo pipefail

readonly vm=${VM_BIN:?VM_BIN is required}
readonly state_dir=${VM_STATE_DIR:?VM_STATE_DIR is required}
readonly architecture=${DSX_SITE_HOST_ARCH:?DSX_SITE_HOST_ARCH is required}
readonly resolved=${DSX_SITE_VMCTL_IMAGE_LOCK:?DSX_SITE_VMCTL_IMAGE_LOCK is required}
readonly hardware_dir=${DSX_DANTE_HARDWARE_DIR:?DSX_DANTE_HARDWARE_DIR is required}

fail() { printf '[vmctl-image-import] ERROR: %s\n' "$*" >&2; exit 1; }
[[ -f $resolved && ! -L $resolved ]] || fail 'resolved image list is missing'

# The parser prints the list only after every entry passed, and its exit status is checked: a bad nvke entry never
# leaves a three-image list behind.
list=$(python3 - "$resolved" "$architecture" <<'PY'
import json
import sys

path, expected_arch = sys.argv[1:]
data = json.load(open(path, encoding="utf-8"))
if data.get("schema") != "dsx-site-vmctl-images-resolved/v1" or data.get("architecture") != expected_arch:
    raise SystemExit("resolved image list schema or architecture mismatch")
expected_tags = {"node": "nico-local/node-arm64", "bmc": "nico-local/bmc", "dpu": "nico-local/dpu-arm64"}
images = data.get("images")
if isinstance(images, dict) and "nvke" in images:
    expected_tags["nvke"] = f"nvke/node-{expected_arch}"
if not isinstance(images, dict) or set(images) != set(expected_tags):
    raise SystemExit("resolved image list must contain node, bmc and dpu, and optionally nvke")
lines = []
for name, tag in expected_tags.items():
    image = images[name]
    if image.get("tag") != tag:
        raise SystemExit(f"unexpected {name} tag")
    artifact = image.get("artifact")
    if not isinstance(artifact, str) or not artifact.startswith("/") or "\t" in artifact:
        raise SystemExit(f"invalid {name} artifact path")
    lines.append(f"{name}\t{tag}\t{artifact}")
print("\n".join(lines))
PY
) || fail 'could not read the resolved image list'
mapfile -t images <<<"$list"
((${#images[@]} == 3 || ${#images[@]} == 4)) || fail 'could not read the resolved image list'
# Only a list with the NVKE image leaves its host key for the pre-up hook to trust.
readonly nvke_key="$hardware_dir/nico-local/nvke-node-arm64/nvke-node-arm64-ssh_host_ed25519_key.pub"
((${#images[@]} == 4)) || rm -f -- "$nvke_key"

# The images import together (each archive is unpacked on its own core), each in its own work directory with its own
# log; a failed import fails the run after the others finish. vmctl publishes each tag on its own.
import_image() {
  local name=$1 tag=$2 artifact=$3 work=$4 public_key
  tar -xf "$artifact" -C "$work" --no-same-owner image.tar.gz ssh_host_ed25519_key.pub ||
    { printf '[vmctl-image-import] ERROR: %s image artifact is not a dsx-site vmctl image: %s\n' "$name" "$artifact"; return 1; }
  public_key=$(<"$work/ssh_host_ed25519_key.pub")
  [[ $public_key =~ ^ssh-ed25519\ [A-Za-z0-9+/]+={0,2}(\ .*)?$ ]] ||
    { printf '[vmctl-image-import] ERROR: invalid %s SSH host public key\n' "$name"; return 1; }
  # vm reopens its output through /proc/self/fd, which fails on a pipe that another user owns (for example a root
  # session that runs this script through sudo). Give it files that this user owns.
  # vmctl waits up to 5 s for its state database; an import that finds it busy (another import publishing) is retried.
  local attempt
  for attempt in 1 2 3 4; do
    "$vm" --state-dir "$state_dir" image import "$work/image.tar.gz" --tag "$tag" --replace </dev/null \
      >"$work/attempt.log" 2>&1 && { cat -- "$work/attempt.log"; return 0; }
    cat -- "$work/attempt.log"
    grep -q "state database is busy" "$work/attempt.log" || break
    printf '[vmctl-image-import] retrying %s: the vm state database was busy\n' "$name"
    sleep "$((attempt * 2 + RANDOM % 3))"
  done
  printf '[vmctl-image-import] ERROR: vm image import of %s failed\n' "$name"
  return 1
}

works=() pids=()
for entry in "${images[@]}"; do
  IFS=$'\t' read -r name tag artifact <<<"$entry"
  [[ -f $artifact && ! -L $artifact ]] || fail "$name image artifact is missing: $artifact"
done
for entry in "${images[@]}"; do
  IFS=$'\t' read -r name tag artifact <<<"$entry"
  work=$(mktemp -d -p "$state_dir" .import.XXXXXX)
  works+=("$work")
  import_image "$name" "$tag" "$artifact" "$work" >"$work/import.log" 2>&1 &
  pids+=("$!")
done
failed=()
for index in "${!images[@]}"; do
  IFS=$'\t' read -r name tag artifact <<<"${images[index]}"
  work=${works[index]}
  if ! wait "${pids[index]}"; then
    cat -- "$work/import.log" >&2
    rm -rf -- "$work"
    failed+=("$name")
    continue
  fi
  cat -- "$work/import.log" >&2
  public_key=$(<"$work/ssh_host_ed25519_key.pub")
  rm -rf -- "$work"
  case "$name" in
    node) key_dir=node-arm64 ;;
    dpu) key_dir=dpu-arm64 ;;
    nvke) key_dir=nvke-node-arm64 ;;
    *) key_dir=bmc ;;
  esac
  install -d -m 0755 "$hardware_dir/nico-local/$key_dir"
  printf '%s\n' "$public_key" >"$hardware_dir/nico-local/$key_dir/$key_dir-ssh_host_ed25519_key.pub"
  chmod 0644 "$hardware_dir/nico-local/$key_dir/$key_dir-ssh_host_ed25519_key.pub"
  printf '[vmctl-image-import] imported %s (%s)\n' "$tag" "$(basename "$artifact")" >&2
done
((${#failed[@]} == 0)) || fail "vm image import failed: ${failed[*]}"
