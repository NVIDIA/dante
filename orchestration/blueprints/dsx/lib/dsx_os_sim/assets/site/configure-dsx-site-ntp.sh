#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# The site's NTP server (the site_ntp_server setting): the simulator host's own clock, served on the gateways the host
# owns on the site's admin and OOB networks and nowhere else. It is for machines of the site that have no clock of
# their own. A stock BlueField-3 DPU BMC is one: it comes up at its firmware's build date, and NICo sets these servers
# on every BMC (its ntp_servers) and compares the BMC's time with its own before it goes on. A simulated BMC takes its
# time from the host and does not need this.
#
# One chronyd per gateway address, because chronyd binds one IPv4 address. Each runs with -x: it never adjusts the
# host's clock (the host may be a container), it only answers. It runs after configure-dsx-site-network.sh, which
# gives the host its gateway addresses; a BMC that booted before that asks again.
#
# Usage: configure-dsx-site-ntp.sh [install|remove]
set -Eeuo pipefail

readonly action=${1:-install}
# Ubuntu confines chronyd with AppArmor (/etc/apparmor.d/usr.sbin.chronyd): it may read /etc/chrony/** and write
# /run/chrony/*, and nothing of the site's own. The configuration and the PID files therefore live there.
readonly etc=${DSX_SITE_NTP_ETC:-/etc/chrony/dsx-site}
readonly run=${DSX_SITE_NTP_RUN:-/run/chrony}
readonly units=${DSX_SITE_NTP_UNIT_DIR:-/etc/systemd/system}
readonly chronyd=${DSX_SITE_NTP_CHRONYD:-/usr/sbin/chronyd}
readonly template=dsx-site-ntp@.service
# site-admin, site-oob, dh-admin, dh-oob: the addresses configure-dsx-site-network.sh puts on the host.
readonly gateways=(10.44.0.1 10.44.1.1 10.45.0.1 10.45.1.1)

fail() { echo "configure-dsx-site-ntp: $*" >&2; exit 1; }
as_root() { if [[ $(id -u) == 0 ]]; then "$@"; else sudo "$@"; fi; }

remove() {
  local address failed=0
  for address in "${gateways[@]}"; do
    as_root systemctl disable --now "dsx-site-ntp@$address.service" >/dev/null 2>&1 || true
    if as_root systemctl is-active --quiet "dsx-site-ntp@$address.service"; then
      echo "configure-dsx-site-ntp: dsx-site-ntp@$address.service is still running" >&2
      failed=1
    fi
  done
  [[ $failed == 0 ]] || return 1
  as_root rm -f -- "$units/$template"
  as_root rm -rf -- "$etc"
  as_root systemctl daemon-reload
  echo "removed the site NTP server"
}

install_server() {
  local address present
  [[ -x $chronyd ]] || fail "chrony is not installed ($chronyd)"
  present=$(ip -4 -o address show | awk '{sub("/.*", "", $4); print $4}')
  for address in "${gateways[@]}"; do
    grep -qxF "$address" <<<"$present" ||
      fail "the host does not have $address; run configure-dsx-site-network.sh first"
  done
  # The distribution's own chronyd listens on every address and would take the port.
  as_root systemctl disable --now chrony.service chronyd.service >/dev/null 2>&1 || true
  as_root install -d -m 0755 "$etc"
  for address in "${gateways[@]}"; do
    # Clients that are not allowed get no answer. cmdport 0 and bindcmdaddress /: no control socket, on the network
    # or as a Unix socket (the four servers would share its default path).
    as_root install -m 0644 /dev/stdin "$etc/$address.conf" <<CONF
# The DSX site's NTP server on $address: the simulator host's clock for the site's own networks.
local stratum 10
bindaddress $address
allow 10.44.0.0/15
allow 10.46.0.0/16
cmdport 0
bindcmdaddress /
pidfile $run/dsx-site-ntp-$address.pid
CONF
  done
  as_root install -m 0644 /dev/stdin "$units/$template" <<UNIT
[Unit]
Description=DSX site NTP server on %i (the simulator host's clock)
After=network-online.target

[Service]
# The servers share the directory, so one that stops must not remove it.
RuntimeDirectory=$(basename "$run")
RuntimeDirectoryPreserve=yes
ExecStart=$chronyd -d -x -f $etc/%i.conf
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
UNIT
  as_root systemctl daemon-reload
  for address in "${gateways[@]}"; do
    as_root systemctl enable --now "dsx-site-ntp@$address.service" >/dev/null ||
      fail "could not start dsx-site-ntp@$address.service"
  done
  local deadline=$((SECONDS + ${DSX_SITE_NTP_WAIT_SECONDS:-20})) missing listening
  while :; do
    missing=()
    # Read the listing once: grep -q closing a pipe from ss early would fail the pipeline under pipefail.
    listening=$(ss -H -uln "sport = :123") || listening=
    for address in "${gateways[@]}"; do
      grep -qF "$address:123" <<<"$listening" || missing+=("$address")
    done
    ((${#missing[@]} == 0)) && break
    ((SECONDS < deadline)) || fail "nothing answers NTP on: ${missing[*]}"
    sleep 1
  done
  echo "PASS: the site NTP server answers on ${gateways[*]}"
}

case "$action" in
  install) install_server ;;
  remove) remove ;;
  *) fail "unknown action: $action (install or remove)" ;;
esac
