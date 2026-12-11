#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Manage the dsx-site host container on this host (runs as root on the host, with Docker).
#   host-container.sh start    build the image when missing, start the container, wait for systemd
#   host-container.sh remove   stop and remove the container (work_dir stays on the host)
# The container is privileged, runs systemd as PID 1 and has its own network namespace. work_dir is bind-mounted at
# the same path, so dsx-site's state, caches and the work-disk bind mounts live on the host's file system.
set -Eeuo pipefail

readonly CONTAINER_NAME=${DSX_SITE_HOST_CONTAINER_NAME:-dsx-site-host}
readonly IMAGE=${DSX_SITE_HOST_CONTAINER_IMAGE:-localhost/dsx-site-host:24.04}
readonly BASE_IMAGE=${DSX_SITE_HOST_CONTAINER_BASE_IMAGE:-docker.io/library/ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391}
readonly WORK_DIR=${DSX_SITE_WORK_DIR:-/var/lib/dsx-site}
readonly OS_RELEASE=/etc/os-release
readonly HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# Modules the site opens or needs early. The container's own kmod cannot always read the host kernel's module
# index, so the host loads them; the kernel loads anything else on demand through the host's modprobe.
readonly MODULES=(kvm vhost vhost_net vhost_vsock tun bridge br_netfilter veth macvlan 8021q vxlan dummy
  ip_tables ip6_tables iptable_nat iptable_filter iptable_mangle ip6table_nat ip6table_filter nf_nat nf_conntrack
  xt_MASQUERADE xt_conntrack xt_addrtype xt_comment nf_tables nft_chain_nat overlay)

log() { printf '[dsx-site host-container] %s\n' "$*" >&2; }
fail() { log "ERROR: $*"; exit 1; }

load_modules() {
  local module missing=()
  for module in "${MODULES[@]}"; do
    [[ -d /sys/module/$module ]] && continue
    modprobe "$module" 2>/dev/null || missing+=("$module")
  done
  ((${#missing[@]} == 0)) || log "modules not available on this kernel (built in or not needed): ${missing[*]}"
}

wait_for_systemd() {
  local state
  for _ in $(seq 1 60); do
    state=$(docker exec "$CONTAINER_NAME" systemctl is-system-running 2>/dev/null || true)
    case $state in
      running|degraded) log "container systemd is $state"; return 0 ;;
    esac
    sleep 2
  done
  docker exec "$CONTAINER_NAME" systemctl --failed --no-pager >&2 || true
  fail "container systemd did not come up (last state: ${state:-unknown})"
}

# The host runs the Ubuntu 24.04 container on its own kernel: it needs Ubuntu 24.04 or later, as validate-host.sh
# checks. A deploy checks it too, before the container exists, because the container would report its own release.
check_host_release() {
  local id version pretty
  # shellcheck source=/dev/null
  {
    id=$(. "$OS_RELEASE" && echo "${ID:-}")
    version=$(. "$OS_RELEASE" && echo "${VERSION_ID:-0}")
    pretty=$(. "$OS_RELEASE" && echo "${PRETTY_NAME:-unknown}")
  }
  [[ $id == ubuntu ]] && dpkg --compare-versions "$version" ge 24.04 ||
    fail "the host container needs an Ubuntu 24.04 or later host, found $pretty"
}

start() {
  check_host_release
  command -v docker >/dev/null || fail "Docker is required on the host (validate-dsx-site-host with fix: true installs it)"
  load_modules
  install -d -m 0755 "$WORK_DIR"
  if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
    log "building $IMAGE from $BASE_IMAGE"
    docker build --quiet --build-arg "BASE_IMAGE=$BASE_IMAGE" -t "$IMAGE" -f "$HERE/Containerfile" "$HERE" >/dev/null
  fi
  if [[ $(docker inspect -f '{{.State.Running}}' "$CONTAINER_NAME" 2>/dev/null || true) == true ]]; then
    log "$CONTAINER_NAME is running"
  elif docker inspect "$CONTAINER_NAME" >/dev/null 2>&1; then
    log "starting existing $CONTAINER_NAME"
    docker start "$CONTAINER_NAME" >/dev/null
  else
    log "creating $CONTAINER_NAME"
    docker run -d --name "$CONTAINER_NAME" --hostname dsx-site \
      --privileged --cgroupns=host -v /sys/fs/cgroup:/sys/fs/cgroup:rw \
      --tmpfs /run --tmpfs /run/lock \
      -v "$WORK_DIR:$WORK_DIR" -v /lib/modules:/lib/modules:ro \
      --restart unless-stopped "$IMAGE" >/dev/null
  fi
  wait_for_systemd
  docker exec "$CONTAINER_NAME" test -c /dev/kvm -a -c /dev/vhost-vsock -a -c /dev/vhost-net ||
    fail "the container does not see /dev/kvm, /dev/vhost-vsock and /dev/vhost-net"
  # A privileged container gets its own device nodes, created 0600. Give them the host's KVM group and group
  # read-write, as on the host, so the operator user can open them through the group.
  docker exec "$CONTAINER_NAME" sh -c 'gid=$(stat -c %g /dev/kvm); for d in /dev/kvm /dev/vhost-net /dev/vhost-vsock /dev/net/tun; do
      [ -c "$d" ] || continue; chgrp "$gid" "$d"; chmod g+rw "$d"; done'
}

remove() {
  docker rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true
  log "removed $CONTAINER_NAME"
}

case ${1:-} in
  start) start ;;
  remove) remove ;;
  *) fail "usage: host-container.sh start|remove" ;;
esac
