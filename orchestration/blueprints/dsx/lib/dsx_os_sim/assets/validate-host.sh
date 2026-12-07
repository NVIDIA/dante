#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Check that this host can run dsx-site. Runs as root. With DSX_SITE_FIX=true, applies the settings that need no
# reboot. Prints one line per check and exits 1 when any check fails.
set -uo pipefail

FIX=${DSX_SITE_FIX:-false}
readonly OPERATOR=${DSX_SITE_OPERATOR:-ubuntu}
readonly WORK_DIR=${DSX_SITE_WORK_DIR:-/var/lib/dsx-site}
readonly MIN_CPUS=${DSX_SITE_MIN_CPUS:-72}
readonly MIN_MEMORY_GIB=${DSX_SITE_MIN_MEMORY_GIB:-350}
readonly MIN_DISK_GIB=${DSX_SITE_MIN_DISK_GIB:-1000}
# true: dsx-site runs in an Ubuntu 24.04 host container (host-container.sh); this host needs Ubuntu 24.04 or later,
# Docker and the kernel.
# false: dsx-site runs on this host, which must be Ubuntu 24.04.
readonly CONTAINER=${DSX_SITE_CONTAINER:-false}
failed=0

pass() { printf 'PASS %-22s %s\n' "$1" "$2"; }
bad() { printf 'FAIL %-22s %s\n' "$1" "$2"; failed=1; }
fixed() { printf 'FIX  %-22s %s\n' "$1" "$2"; }
# A host that dsx-site does not support is not changed: with DSX_SITE_FIX=true, the checks after a failed os check
# only report.
no_fix_on_unsupported_os() {
  if ((failed)) && [[ $FIX == true ]]; then
    printf 'NOTE %-22s %s\n' fix "the host OS is not supported: no setting is changed"
    FIX=false
  fi
}

# OS and architecture
. /etc/os-release
if [[ $CONTAINER == true ]]; then
  [[ ${ID:-} == ubuntu ]] && dpkg --compare-versions "${VERSION_ID:-0}" ge 24.04 &&
    pass os "$PRETTY_NAME (dsx-site runs in an Ubuntu 24.04 container)" || bad os "need Ubuntu 24.04 or later, found ${PRETTY_NAME:-unknown}"
  no_fix_on_unsupported_os
  if command -v docker >/dev/null && docker info >/dev/null 2>&1; then
    pass docker "$(docker version --format '{{.Server.Version}}' 2>/dev/null)"
  elif [[ $FIX == true ]]; then
    DEBIAN_FRONTEND=noninteractive apt-get update -q >/dev/null && DEBIAN_FRONTEND=noninteractive apt-get install -y -q docker.io >/dev/null &&
      systemctl enable --now docker >/dev/null 2>&1 && fixed docker "installed docker.io" || bad docker "could not install docker.io"
  else
    bad docker "Docker is required on the host"
  fi
else
  # dsx-site.sh has package locks for this release only.
  [[ ${ID:-} == ubuntu && ${VERSION_CODENAME:-} == noble ]] && pass os "$PRETTY_NAME" ||
    bad os "need Ubuntu 24.04 (noble), found ${PRETTY_NAME:-unknown} (on a later Ubuntu release, enable host_container)"
  no_fix_on_unsupported_os
fi
arch=$(dpkg --print-architecture)
[[ $arch == arm64 ]] && pass architecture "$arch" || bad architecture "need arm64, found $arch"

# Size
cpus=$(nproc)
mem_gib=$(( $(awk '/^MemTotal:/ {print $2}' /proc/meminfo) / 1024 / 1024 ))
install -d -m 0755 "$WORK_DIR" 2>/dev/null || true
disk_gib=$(( $(df --output=avail -k "$WORK_DIR" | tail -1) / 1024 / 1024 ))
(( cpus >= MIN_CPUS )) && pass cpus "$cpus" || bad cpus "need $MIN_CPUS, found $cpus"
(( mem_gib >= MIN_MEMORY_GIB )) && pass memory "${mem_gib} GiB" || bad memory "need $MIN_MEMORY_GIB GiB, found $mem_gib GiB"
(( disk_gib >= MIN_DISK_GIB )) && pass disk "${disk_gib} GiB free in $WORK_DIR" || bad disk "need $MIN_DISK_GIB GiB free in $WORK_DIR, found $disk_gib GiB"

# Operator user (in container mode the container image provides it)
if [[ $CONTAINER == true ]]; then
  # The host container image creates one user, ubuntu.
  [[ $OPERATOR == ubuntu ]] && pass operator "$OPERATOR (in the host container)" ||
    bad operator "the host container provides only the user ubuntu, not $OPERATOR"
elif id "$OPERATOR" >/dev/null 2>&1; then
  pass operator "$OPERATOR"
elif [[ $FIX == true ]]; then
  useradd --create-home --shell /bin/bash "$OPERATOR" && fixed operator "created $OPERATOR"
else
  bad operator "user $OPERATOR does not exist"
fi

# KVM devices: present, one group, group read-write; the operator in that group
modprobe -a vhost_vsock vhost_net tun 2>/dev/null || true
if [[ -c /dev/kvm ]]; then
  gid=$(stat -c %g /dev/kvm)
  ok=1
  for d in /dev/kvm /dev/vhost-net /dev/vhost-vsock; do
    if [[ ! -c $d ]]; then bad kvm-devices "$d is missing"; ok=0; continue; fi
    if [[ $(stat -c %g "$d") != "$gid" ]] || (( (8#$(stat -c %a "$d") & 8#060) != 8#060 )); then
      if [[ $FIX == true ]]; then chgrp "$gid" "$d" && chmod g+rw "$d" && fixed kvm-devices "$d group $gid rw (until reboot)"
      else bad kvm-devices "$d is not group $gid read-write"; ok=0; fi
    fi
  done
  (( ok )) && pass kvm-devices "group $(getent group "$gid" | cut -d: -f1) ($gid)"
  if [[ $CONTAINER != true ]] && id "$OPERATOR" >/dev/null 2>&1 && ! id -G "$OPERATOR" | tr ' ' '\n' | grep -qx "$gid"; then
    if [[ $FIX == true ]]; then usermod -a -G "$(getent group "$gid" | cut -d: -f1)" "$OPERATOR" && fixed kvm-group "added $OPERATOR"
    else bad kvm-group "$OPERATOR is not in group $gid"; fi
  fi
else
  bad kvm-devices "/dev/kvm is missing"
fi

# Nested virtualization (the EL2 VMaaS worker)
# arm64 nested KVM needs Linux 6.16 or later and kvm-arm.mode=nested. Ubuntu 24.04's GA kernel (6.8) is older: install
# a newer kernel. Both changes need a reboot, which this check never does.
kernel=$(uname -r)
IFS=. read -r kmajor kminor _ <<<"$kernel"
if (( kmajor > 6 || (kmajor == 6 && kminor >= 16) )); then
  pass kernel "$kernel"
else
  bad kernel "need Linux 6.16 or later for arm64 nested KVM, found $kernel"
fi
if grep -qw 'kvm-arm.mode=nested' /proc/cmdline; then
  # KVM reports whether nested virtualization (NV2) is active; the command-line flag alone is not proof.
  if dmesg 2>/dev/null | grep -q 'VHE+NV2 mode initialized'; then
    pass nested-virt "kvm-arm.mode=nested, VHE+NV2 initialized"
  elif dmesg 2>/dev/null | grep -q 'kvm \['; then
    bad nested-virt "kvm-arm.mode=nested is set but KVM did not report VHE+NV2 mode (see dmesg | grep kvm)"
  else
    pass nested-virt "kvm-arm.mode=nested (KVM boot messages are no longer in dmesg)"
  fi
else
  bad nested-virt "add kvm-arm.mode=nested to the kernel command line and reboot"
fi

# Unprivileged user namespaces (vmctl's rootless network namespaces)
set_sysctl() {
  local key=$1 want=$2 name=$3 file=/etc/sysctl.d/80-dsx-site.conf
  if [[ $FIX == true ]]; then
    touch "$file"; sed -i "/^$key *=/d" "$file"; printf '%s = %s\n' "$key" "$want" >>"$file"
    sysctl -qw "$key=$want" && fixed "$name" "$key=$want"
  else
    bad "$name" "$key must be $want"
  fi
}
if [[ $(sysctl -n kernel.apparmor_restrict_unprivileged_userns 2>/dev/null || echo 0) != 0 ]]; then
  set_sysctl kernel.apparmor_restrict_unprivileged_userns 0 userns
else
  pass userns "allowed"
fi
# Neighbor table: the simulated management networks hold more neighbors than the default 1024
for v in 4 6; do
  cur=$(sysctl -n net.ipv$v.neigh.default.gc_thresh3 2>/dev/null || echo 0)
  if (( cur > 1024 )); then pass "neigh-ipv$v" "gc_thresh3=$cur"
  else
    set_sysctl net.ipv$v.neigh.default.gc_thresh1 4096 "neigh-ipv$v" >/dev/null
    set_sysctl net.ipv$v.neigh.default.gc_thresh2 8192 "neigh-ipv$v" >/dev/null
    set_sysctl net.ipv$v.neigh.default.gc_thresh3 16384 "neigh-ipv$v"
  fi
done

# dnsmasq AppArmor profile in complain mode (it denies the site's dnsmasq configuration files)
if [[ -e /etc/apparmor.d/usr.sbin.dnsmasq ]] && command -v aa-status >/dev/null && aa-status 2>/dev/null | sed -n '/enforce mode/,/complain mode/p' | grep -q dnsmasq; then
  if [[ $FIX == true ]] && command -v aa-complain >/dev/null; then aa-complain /etc/apparmor.d/usr.sbin.dnsmasq >/dev/null && fixed apparmor-dnsmasq "complain mode"
  else bad apparmor-dnsmasq "the dnsmasq profile enforces; set complain mode"; fi
else
  pass apparmor-dnsmasq "not enforcing"
fi

# Existing simulator
if [[ -f $WORK_DIR/dsx-site/markers/bringup-complete ]]; then
  pass existing "a completed dsx-site is on this host ($WORK_DIR); start reuses it"
else
  pass existing "none complete"
fi

exit "$failed"
