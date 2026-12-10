#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Start the site's emulated hardware: the role stacks (hosts, DPUs, their BMCs and networks) that
# split-dsx-site-stack.py wrote. Nothing here installs NICo or Kubernetes.
#
# The images come from the dsx-site catalog (build-vmctl-images.sh, DSX_SITE_IMAGE_BUILDER); they are imported again
# only when the stacks or the resolved image list change. The role stacks share the lab networks, which vmctl does
# not adopt once a stack created them, so they are created here first; then the pre-up hook attaches the site's own
# networking, and each stack starts. A stack whose machine configuration changed (a new image or environment) is
# recreated.
#
# DSX_SITE_STACK_START (the stack_start setting): parallel, the default, starts the first stack (csc) and then the
# others together, each with its own log; serial starts one stack at a time.
set -Eeuo pipefail

readonly vm=${VM_BIN:?VM_BIN is required}
readonly state_dir=${VM_STATE_DIR:?VM_STATE_DIR is required}
readonly manifests=${DSX_SITE_STACK_MANIFESTS:?DSX_SITE_STACK_MANIFESTS is required}
readonly image_builder=${DSX_SITE_IMAGE_BUILDER:?DSX_SITE_IMAGE_BUILDER is required}
readonly image_input=${DSX_SITE_VMCTL_IMAGE_LOCK:?DSX_SITE_VMCTL_IMAGE_LOCK is required}
readonly asset_digest=${DSX_SITE_ASSETS_SHA256:?DSX_SITE_ASSETS_SHA256 is required}
readonly pre_up_hook=${DSX_SITE_PRE_UP_HOOK:-}
readonly machine_count=${DSX_SITE_MACHINE_COUNT:-4}
readonly node_image=${NICO_LOCAL_NODE_IMAGE:-nico-local/node-arm64}
# The BMC guests read their container reference from this variable (valueFrom env in the stack).
: "${NICO_LOCAL_BMC_IMAGE:?NICO_LOCAL_BMC_IMAGE is required}"
export NICO_LOCAL_BMC_IMAGE
readonly phase_dir="$state_dir/dsx-site-phases"
readonly start_mode=${DSX_SITE_STACK_START:-parallel}

log() { printf '[dsx-site-stacks] %s\n' "$*" >&2; }
fail() { log "ERROR: $*"; exit 1; }

[[ $machine_count =~ ^[1-9][0-9]*$ ]] || fail "DSX_SITE_MACHINE_COUNT must be a positive integer"
[[ $start_mode == parallel || $start_mode == serial ]] || fail "DSX_SITE_STACK_START must be parallel or serial"
install -d -m 0755 "$phase_dir"
IFS=: read -r -a stacks <<<"$manifests"
((${#stacks[@]} > 0)) || fail "no stack manifests were provided"
for manifest in "${stacks[@]}"; do
  [[ -f $manifest && ! -L $manifest ]] || fail "stack manifest is missing or unsafe: $manifest"
  "$vm" --state-dir "$state_dir" stack validate -f "$manifest"
done
[[ -x $image_builder && ! -L $image_builder ]] || fail "image builder is missing or not executable: $image_builder"

stack_up() { "$vm" --state-dir "$state_dir" stack up --force -f "$1"; }
[[ -f $image_input && ! -L $image_input ]] || fail "resolved image list is missing or unsafe: $image_input"

# Every image a stack names must be present before stack up: the node and BMC images, then each manifest's.
missing_image() {
  local present required
  present=$("$vm" --state-dir "$state_dir" image list | awk 'NR > 1 && $NF == "yes" { print $2 }')
  for required in "$node_image" nico-local/bmc \
    $(python3 -c 'import sys, yaml
for path in sys.argv[1:]:
    with open(path) as stream:
        for guest in yaml.safe_load(stream)["vms"].values():
            print(guest["image"])' "${stacks[@]}" | sort -u); do
    grep -Fqx -- "$required" <<<"$present" || { printf '%s\n' "$required"; return 0; }
  done
  return 1
}
input_digest="$asset_digest:$(uname -m):$(sha256sum "${stacks[@]}" "$image_input" | sha256sum | awk '{ print $1 }')"
stamp="$phase_dir/stack-images-input.sha256"
if missing_image >/dev/null || [[ ! -f $stamp || $(<"$stamp") != "$input_digest" ]]; then
  "$image_builder"
  if missing=$(missing_image); then
    fail "the image builder did not provide $missing, which the stacks use"
  fi
  printf '%s\n' "$input_digest" >"$stamp"
fi

ensure_network() {
  "$vm" --state-dir "$state_dir" network inspect "$1" >/dev/null 2>&1 ||
    "$vm" --state-dir "$state_dir" network create --mtu "$2" "$1" >/dev/null
}
if ((${#stacks[@]} > 1)); then
  ensure_network bmc-admin 1500
  ensure_network fabric 1500
  for ((number = 1; number <= machine_count; number++)); do
    ensure_network "host-link-$number" 1500
  done
fi
if [[ -n $pre_up_hook ]]; then
  [[ -x $pre_up_hook && ! -L $pre_up_hook ]] || fail "pre-up hook is missing or not executable: $pre_up_hook"
  "$pre_up_hook"
fi

# Start one stack, writing its output to $2. vmctl does not recreate machines whose image or environment changed, so
# such a stack is taken down and started again. The role stacks share networks created above, so those and anything
# the pre-up hook attached stay in place.
start_stack() {
  local manifest=$1 output=$2
  stack_up "$manifest" >"$output" 2>&1 && return 0
  grep -q "stack machine configuration changed" "$output" || return 1
  printf '[dsx-site-stacks] recreating %s after its machine configuration changed\n' "$manifest" >>"$output"
  "$vm" --state-dir "$state_dir" stack down --force --remove-orphans -f "$manifest" >>"$output" 2>&1 &&
    stack_up "$manifest" >>"$output" 2>&1
}

stack_log() { printf '%s/stack-up-%s.log\n' "$phase_dir" "$(basename "$1" .yaml)"; }

# Start the first stack (csc) by itself, then the others: one at a time (serial), or together (parallel). Starting
# host VMs together can fail QEMU's KVM CPU probe when this host is itself a VM (nested virtualization); serial avoids
# that. Each stack's output is printed when it finishes.
failed=()
log "starting ${stacks[0]}"
if ! start_stack "${stacks[0]}" "$(stack_log "${stacks[0]}")"; then
  cat -- "$(stack_log "${stacks[0]}")" >&2 || true
  fail "stack failed: ${stacks[0]}"
fi
cat -- "$(stack_log "${stacks[0]}")" >&2 || true
log "ready: ${stacks[0]}"
if [[ $start_mode == serial ]]; then
  for manifest in "${stacks[@]:1}"; do
    log "starting $manifest"
    start_stack "$manifest" "$(stack_log "$manifest")" || failed+=("$manifest")
    cat -- "$(stack_log "$manifest")" >&2 || true
    ((${#failed[@]} == 0)) || fail "stack failed: $manifest"
    log "ready: $manifest"
  done
else
  pids=()
  for manifest in "${stacks[@]:1}"; do
    log "starting $manifest"
    start_stack "$manifest" "$(stack_log "$manifest")" &
    pids+=("$!")
  done
  for index in "${!pids[@]}"; do
    manifest=${stacks[index + 1]}
    if wait "${pids[index]}"; then
      cat -- "$(stack_log "$manifest")" >&2 || true
      log "ready: $manifest"
    else
      cat -- "$(stack_log "$manifest")" >&2 || true
      failed+=("$manifest")
    fi
  done
  ((${#failed[@]} == 0)) || fail "stacks failed: ${failed[*]}"
fi
log "the site's hosts, DPUs, BMCs and networks are running"
