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
# Each server is stopped through its own command socket (chronyc shutdown) and not by a signal alone. On a host that
# is itself a container, the service manager can carry a label that chronyd's AppArmor profile does not accept
# signals from: the kill is denied, the unit reads as stopped and chronyd keeps answering. A request on the socket
# needs no signal, and the profile is left as the distribution ships it.
#
# Usage: configure-dsx-site-ntp.sh [install|remove]
set -Eeuo pipefail

readonly action=${1:-install}
# Ubuntu confines chronyd with AppArmor (/etc/apparmor.d/usr.sbin.chronyd): it may read /etc/chrony/** and write
# /run/chrony/*, and nothing of the site's own. The configuration, the PID files and the command sockets therefore
# live there.
readonly etc=${DSX_SITE_NTP_ETC:-/etc/chrony/dsx-site}
readonly run=${DSX_SITE_NTP_RUN:-/run/chrony}
readonly units=${DSX_SITE_NTP_UNIT_DIR:-/etc/systemd/system}
readonly chronyd=${DSX_SITE_NTP_CHRONYD:-/usr/sbin/chronyd}
readonly chronyc=${DSX_SITE_NTP_CHRONYC:-/usr/bin/chronyc}
# The user chronyd runs as once it has its port. Ubuntu's chrony package creates it.
readonly user=${DSX_SITE_NTP_USER:-_chrony}
readonly template=dsx-site-ntp@.service
# site-admin, site-oob, dh-admin, dh-oob: the addresses configure-dsx-site-network.sh puts on the host.
readonly gateways=(10.44.0.1 10.44.1.1 10.45.0.1 10.45.1.1)

fail() { echo "configure-dsx-site-ntp: $*" >&2; exit 1; }
socket_of() { echo "$run/dsx-site-ntp-$1.sock"; }
as_root() { if [[ $(id -u) == 0 ]]; then "$@"; else sudo "$@"; fi; }

# Ask the servers that still answer to exit, each over its own command socket. systemd reports a unit as stopped
# even when its signal to chronyd was denied, so a stopped unit does not mean a stopped server. A server without a
# socket (one that an earlier version of this script started) cannot be asked; the check after this reports it.
ask_listeners_to_exit() {
  local address listening output
  listening=$(ss -H -uln "sport = :123") || return 0
  for address in "${gateways[@]}"; do
    grep -qF "$address:123" <<<"$listening" || continue
    as_root test -e "$(socket_of "$address")" || continue
    echo "configure-dsx-site-ntp: the server on $address still answers; asking it to exit over its command socket" >&2
    output=$(as_root "$chronyc" -h "$(socket_of "$address")" shutdown 2>&1) ||
      echo "configure-dsx-site-ntp: chronyc shutdown for $address failed: ${output:-no output}" >&2
  done
}

# Stop the servers, confirm that they are stopped, and only then remove their unit and configuration. When a stop
# cannot be confirmed, both stay, so that a later run can try again. The unit template goes last: destroy-dsx-site
# looks for it, so a removal that was interrupted is taken up again too.
remove() {
  local address unit output listening failed=0 deadline=$((SECONDS + ${DSX_SITE_NTP_WAIT_SECONDS:-20}))
  for address in "${gateways[@]}"; do
    unit="dsx-site-ntp@$address.service"
    # Without the template systemd does not know the unit: an earlier run removed it, and there is nothing to stop.
    if ! output=$(as_root systemctl disable --now "$unit" 2>&1) && [[ -e $units/$template ]]; then
      echo "configure-dsx-site-ntp: systemctl disable --now $unit failed: ${output:-no output}" >&2
      failed=1
    fi
    if as_root systemctl is-active --quiet "$unit"; then
      echo "configure-dsx-site-ntp: $unit is still running" >&2
      failed=1
    fi
  done
  ask_listeners_to_exit
  # A server that systemd reports as stopped must also have let go of its address.
  while :; do
    if ! listening=$(ss -H -uln "sport = :123"); then
      echo "configure-dsx-site-ntp: cannot list the NTP listeners (ss failed)" >&2
      failed=1
      break
    fi
    grep -qF -f <(printf '%s:123\n' "${gateways[@]}") <<<"$listening" || break
    if ((SECONDS >= deadline)); then
      for address in "${gateways[@]}"; do
        ! grep -qF "$address:123" <<<"$listening" ||
          echo "configure-dsx-site-ntp: something still answers NTP on $address" >&2
      done
      failed=1
      break
    fi
    sleep 1
  done
  if [[ $failed != 0 ]]; then
    echo "configure-dsx-site-ntp: the site NTP server is not confirmed stopped; its unit and configuration are kept" >&2
    return 1
  fi
  as_root rm -rf -- "$etc" || fail "could not remove $etc"
  as_root rm -f -- "$units/$template" || fail "could not remove $units/$template"
  as_root systemctl daemon-reload || fail "systemctl daemon-reload failed after the site NTP server was removed"
  echo "removed the site NTP server"
}

install_server() {
  local address present group
  [[ -x $chronyd ]] || fail "chrony is not installed ($chronyd)"
  [[ -x $chronyc ]] || fail "chrony is not installed ($chronyc)"
  group=$(id -gn "$user") || fail "chrony's user $user does not exist"
  present=$(ip -4 -o address show | awk '{sub("/.*", "", $4); print $4}')
  for address in "${gateways[@]}"; do
    grep -qxF "$address" <<<"$present" ||
      fail "the host does not have $address; run configure-dsx-site-network.sh first"
  done
  # The distribution's own chronyd listens on every address and would take the port.
  as_root systemctl disable --now chrony.service chronyd.service >/dev/null 2>&1 || true
  as_root install -d -m 0755 "$etc"
  for address in "${gateways[@]}"; do
    # Clients that are not allowed get no answer. cmdport 0: no control socket on the network. The Unix socket is
    # the server's own (the four would share the default path) and is what stops it; chronyd serves it only from a
    # directory that belongs to its user and that others cannot enter, so root and that user alone can reach it.
    as_root install -m 0644 /dev/stdin "$etc/$address.conf" <<CONF
# The DSX site's NTP server on $address: the simulator host's clock for the site's own networks.
local stratum 10
bindaddress $address
allow 10.44.0.0/15
allow 10.46.0.0/16
cmdport 0
bindcmdaddress $(socket_of "$address")
user $user
pidfile $run/dsx-site-ntp-$address.pid
CONF
  done
  as_root install -m 0644 /dev/stdin "$units/$template" <<UNIT
[Unit]
Description=DSX site NTP server on %i (the simulator host's clock)
After=network-online.target

[Service]
# The servers share the directory, so one that stops must not remove it. It belongs to chronyd's user: chronyd
# does not serve a command socket from a directory of another owner.
ExecStartPre=/usr/bin/install -d -m 0750 -o $user -g $group $run
ExecStart=$chronyd -d -x -f $etc/%i.conf
# chronyd exits on this request. A signal comes only after it, and is not needed when the request was served.
ExecStop=-$chronyc -h $(socket_of %i) shutdown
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
