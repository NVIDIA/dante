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
# DSX_SITE_STACK_START (the stack_start setting): parallel, the default, starts every stack together, each with its
# own log; serial starts one stack at a time.
#
# Each guest whose stack entry sets DSX_GUEST_HOST_KEY gets its own SSH host key before it boots: the key is made here
# once (ssh/guest-host-keys/<guest> in the state directory, mode 0600) and reaches the guest on vmctl's config drive,
# through the host variable that the entry's valueFrom names. Only vm stack up gets these variables.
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
readonly host_key_dir="$state_dir/ssh/guest-host-keys"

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

# The guests that take a host key from the config drive, and the host variable each one names: "<guest> <variable>".
host_key_guests=$(python3 -c 'import re, sys, yaml
for path in sys.argv[1:]:
    with open(path) as stream:
        for name, guest in yaml.safe_load(stream)["vms"].items():
            source = ((guest.get("env") or {}).get("DSX_GUEST_HOST_KEY") or {}).get("valueFrom") or {}
            if not source:
                continue
            if not re.fullmatch(r"[a-z0-9-]+", name) or not re.fullmatch(r"DSX_SITE_GUEST_HOST_KEY_[A-Z0-9_]+", source.get("env", "")):
                sys.exit(f"{path}: {name} takes DSX_GUEST_HOST_KEY from an unexpected source")
            print(name, source["env"])' "${stacks[@]}") || fail "could not read the guests' host key sources"
host_key_variables=()
install -d -m 0700 "$host_key_dir"
while read -r guest variable; do
  [[ -n $guest ]] || continue
  key="$host_key_dir/$guest"
  if [[ ! -e $key ]]; then
    rm -f -- "$key.pending" "$key.pending.pub"
    ssh-keygen -q -t ed25519 -N '' -C "dsx-site-$guest" -f "$key.pending" </dev/null || fail "could not make the host key of $guest"
    mv -f -- "$key.pending.pub" "$key.pub"
    mv -f -- "$key.pending" "$key"
  fi
  # A key that is not the one its public half records would leave the guest unverifiable.
  [[ -f $key && ! -L $key && $(stat -c %a "$key") == 600 ]] || fail "the host key of $guest is not a private 0600 file"
  public=$(ssh-keygen -y -f "$key" </dev/null) || fail "the host key of $guest is unreadable"
  [[ $public == ssh-ed25519\ * && -f $key.pub && $(cut -d' ' -f1-2 "$key.pub") == "$(cut -d' ' -f1-2 <<<"$public")" ]] ||
    fail "the host key of $guest does not match $key.pub"
  host_key_variables+=("$variable=$key")
done <<<"$host_key_guests"
readonly host_key_variables

# vm stack up with the guests' host keys in its environment (base64, one line each). export is a shell builtin, so the
# keys never appear in a command line.
stack_up() {
  (
    for entry in ${host_key_variables[@]+"${host_key_variables[@]}"}; do
      export "${entry%%=*}=$(base64 -w0 <"${entry#*=}")"
    done
    exec "$vm" --state-dir "$state_dir" stack up --force -f "$1"
  )
}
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
  local manifest=$1 output=$2 attempt
  stack_up "$manifest" >"$output" 2>&1 && return 0
  # vmctl aborts a stack up when a network it resolved changed before it applied the stack, and says to retry (see
  # the shared networks below). The start order avoids that; this retry covers what the order does not.
  for attempt in 1 2 3; do
    grep -q "stack changed during the operation" "$output" || break
    printf '[dsx-site-stacks] retrying %s: a shared network changed during stack up (retry %d)\n' "$manifest" "$attempt" >>"$output"
    sleep "$((attempt * 2 + RANDOM % 3))"
    stack_up "$manifest" >>"$output" 2>&1 && return 0
  done
  grep -q "stack machine configuration changed" "$output" || return 1
  printf '[dsx-site-stacks] recreating %s after its machine configuration changed\n' "$manifest" >>"$output"
  "$vm" --state-dir "$state_dir" stack down --force --remove-orphans -f "$manifest" >>"$output" 2>&1 &&
    stack_up "$manifest" >>"$output" 2>&1
}

stack_log() { printf '%s/stack-up-%s.log\n' "$phase_dir" "$(basename "$1" .yaml)"; }

# The networks that a stack's guests (NICs and device uplinks) share with another stack's.
shared_networks() {
  python3 -c 'import sys, yaml
def names(node, parent=None):
    if isinstance(node, dict):
        for key, value in node.items():
            if key == "network" and isinstance(value, str):
                yield value
            else:
                yield from names(value, key)
    elif isinstance(node, list):
        for value in node:
            if isinstance(value, str):
                if parent == "nics":
                    yield value
            else:
                yield from names(value, parent)
def used(path):
    with open(path) as stream:
        return set(names((yaml.safe_load(stream) or {}).get("vms") or {}))
mine = used(sys.argv[1])
others = set().union(*(used(path) for path in sys.argv[2:]))
print("\n".join(sorted(mine & others)))' "$@"
}

# A network has a running namespace once a guest attaches to it or it is exported to the host (the pre-up hook's).
network_running() {
  "$vm" --state-dir "$state_dir" network inspect --format json "$1" 2>/dev/null | python3 -c 'import json, sys
try:
    view = json.load(sys.stdin)
except ValueError:
    sys.exit(1)
network = view.get("network")
sys.exit(0 if isinstance(network, str) or (isinstance(network, dict) and network.get("namespace_pid", 0) > 0) else 1)'
}

failed=()
if [[ $start_mode == serial ]]; then
  # One stack at a time, csc and the fabric stack first. Starting host VMs together can fail QEMU's KVM CPU probe
  # when this host is itself a VM (nested virtualization).
  ordered=("${stacks[0]}") rest=()
  for manifest in "${stacks[@]:1}"; do
    if [[ $(basename "$manifest") == stack-fabric.yaml ]]; then ordered+=("$manifest"); else rest+=("$manifest"); fi
  done
  for manifest in "${ordered[@]}" ${rest[@]+"${rest[@]}"}; do
    log "starting $manifest"
    start_stack "$manifest" "$(stack_log "$manifest")" || failed+=("$manifest")
    cat -- "$(stack_log "$manifest")" >&2 || true
    ((${#failed[@]} == 0)) || fail "stack failed: $manifest"
    log "ready: $manifest"
  done
  log "the site's hosts, DPUs, BMCs and networks are running"
  exit 0
fi

# Parallel: every stack starts together; each stack's output is printed when it finishes.
#
# vmctl starts a network's namespace when the first guest attaches to it and records it on the network, and a stack up
# fails ("stack changed during the operation", "saved network configuration changed") when a network it resolved
# changed before it applied the stack. The networks of the stack networks manifest exist before any stack starts, so
# the only such change is a shared network's namespace starting. Every network the csc and data hall stacks share
# with each other is exported to the host by the pre-up hook, so its namespace is already running. The fabric
# stack's router shares each data hall DPU's uplink networks, which nothing else attaches: the fabric stack starts
# first, and the others start as soon as those uplinks are running (seconds: the router is the fabric stack's only
# guest), or when the fabric stack ends. The csc stack has no network to wait for.
fabric=() rest=()
for manifest in "${stacks[@]}"; do
  if [[ $(basename "$manifest") == stack-fabric.yaml ]]; then fabric+=("$manifest"); else rest+=("$manifest"); fi
done
started=() pids=()
start_in_background() {
  log "starting $1"
  start_stack "$1" "$(stack_log "$1")" &
  pids+=("$!")
  started+=("$1")
}
if ((${#fabric[@]} > 0)); then
  start_in_background "${fabric[0]}"
  uplinks=$(shared_networks "${fabric[0]}" ${rest[@]+"${rest[@]}"}) || fail "could not read the stacks' networks"
  waiting=()
  for network in $uplinks; do waiting+=("$network"); done
  for ((poll = 0; ${#waiting[@]} > 0 && poll < 90; poll++)); do
    remaining=()
    for network in "${waiting[@]}"; do network_running "$network" || remaining+=("$network"); done
    waiting=(${remaining[@]+"${remaining[@]}"})
    ((${#waiting[@]} > 0)) && kill -0 "${pids[0]}" 2>/dev/null || break
    sleep 2
  done
  ((${#waiting[@]} == 0)) || log "starting the other stacks before these shared networks run: ${waiting[*]}"
fi
for manifest in ${rest[@]+"${rest[@]}"}; do start_in_background "$manifest"; done
for index in "${!pids[@]}"; do
  manifest=${started[index]}
  if wait "${pids[index]}"; then
    cat -- "$(stack_log "$manifest")" >&2 || true
    log "ready: $manifest"
  else
    cat -- "$(stack_log "$manifest")" >&2 || true
    failed+=("$manifest")
  fi
done
((${#failed[@]} == 0)) || fail "stacks failed: ${failed[*]}"
log "the site's hosts, DPUs, BMCs and networks are running"
