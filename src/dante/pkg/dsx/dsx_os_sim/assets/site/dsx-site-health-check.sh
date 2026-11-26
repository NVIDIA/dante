#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly redfish_curl=${DSX_SITE_OPERATOR_HOME:-$HOME}/dsx-redfish-curl.sh
readonly roles=(csc dhs dh dh2 dh3)
readonly expected_host_arch=${DSX_SITE_HOST_ARCH:-arm64}
declare -A host_bmc_ip=([csc]=10.44.1.14 [dhs]=10.44.1.24 [dh]=10.45.1.34 [dh2]=10.45.1.44 [dh3]=10.45.1.54)
declare -A dpu_bmc_ip=([csc]=10.44.1.11 [dhs]=10.44.1.21 [dh]=10.45.1.31 [dh2]=10.45.1.41 [dh3]=10.45.1.51)
declare -A host_serial=(
  [csc]=DSX-CSC-0001
  [dhs]=DSX-DHS-0001
  [dh]=DSX-DH-0001
  [dh2]=DSX-DH-0002
  [dh3]=DSX-DH-0003
)
declare -A dpu_serial=(
  [csc]=MT020000010003
  [dhs]=MT020000020003
  [dh]=MT020000030003
  [dh2]=MT020000040003
  [dh3]=MT020000050003
)

vm_shell() {
  local output deadline
  # Allow a guest that is mid-reboot (firmware network boot adds minutes) to come back.
  deadline=$((SECONDS + 300))
  until output=$(timeout --kill-after=5s 30s "$vm" shell "$@" 2>&1); do
    if ((SECONDS >= deadline)); then
      printf 'FAIL: vm shell %s: ' "$*" >&2
      printf '%s\n' "$output" | LC_ALL=C tr -cd '\11\12\40-\176' >&2
      return 1
    fi
    sleep 5
  done
  # A guest whose DHCP server sets a hostname missing from /etc/hosts (NICo's, once it manages the unit) makes every
  # sudo warn on stderr, which vm shell merges into the output; drop that warning so it cannot corrupt a value.
  printf '%s\n' "$output" | grep -v '^sudo: unable to resolve host ' | LC_ALL=C tr -cd '\11\12\40-\176'
}

arch_matches() {
  case "$1:$2" in
    arm64:aarch64|amd64:x86_64) return 0 ;;
    *) return 1 ;;
  esac
}

# nico_owned BMC IP: a DHS or DH BMC after NICo's machine ingest. NICo rotated it to a credential the simulator does
# not hold, so its factory credential gets 401, while its Redfish service answers (the service root needs none).
# Identity and power are then NICo's to check; the BMC itself is up.
nico_owned() {
  local empty code root
  empty=$(mktemp)
  code=$("$redfish_curl" "$1" "$2" /redfish/v1/AccountService/Accounts --silent --output /dev/null --write-out '%{http_code}')
  root=$(DSX_REDFISH_CONFIG="$empty" "$redfish_curl" "$1" "$2" /redfish/v1 --silent --output /dev/null --write-out '%{http_code}')
  rm -f -- "$empty"
  [[ $code == 401 && $root == 200 ]]
}

ps_output=$("$vm" ps)
for role in "${roles[@]}"; do
  echo "CHECK: $role"
  for suffix in host host-bmc dpu dpu-bmc; do
    guest="$role-$suffix"
    awk -v guest="$guest" '$2 == guest && $5 == "Up" { found = 1 } END { exit !found }' \
      <<<"$ps_output" || { echo "FAIL: $guest is not running" >&2; exit 1; }
  done

  host_details=$("$vm" inspect "$role-host")
  if [[ $(python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])' <<<"$host_details") == \
      nico-local/blank-host ]]; then
    # A blank host behind its DPU runs no OS until NICo installs one; check its hardware identity.
    read -r actual_host_serial actual_host_arch < <(python3 -c \
      'import json,sys; d=json.load(sys.stdin); print(d["smbios_serial"], d["arch"])' \
      <<<"$host_details")
  else
    actual_host_serial=$(vm_shell "$role-host" -- sudo cat /sys/class/dmi/id/product_serial)
    actual_host_arch=$(vm_shell "$role-host" -- uname -m)
  fi
  [[ $actual_host_serial == "${host_serial[$role]}" ]] || {
    printf 'FAIL: %s serial is %q, expected %s\n' "$role-host" "$actual_host_serial" "${host_serial[$role]}" >&2
    exit 1
  }
  arch_matches "$expected_host_arch" "$actual_host_arch" || {
    printf 'FAIL: %s architecture does not match expected %s\n' \
      "$role-host" "$expected_host_arch" >&2
    exit 1
  }

  dpu_details=$("$vm" inspect "$role-dpu")
  if [[ $(python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])' <<<"$dpu_details") == \
      nico-local/blank-dpu ]]; then
    # A DPF DPU runs no OS until DPF installs the stock BFB, then the BFB's (with its own host keys); check its
    # hardware identity.
    read -r actual_dpu_serial actual_dpu_arch < <(python3 -c \
      'import json,sys; d=json.load(sys.stdin); print(d["smbios_serial"], d["arch"])' <<<"$dpu_details")
  else
    actual_dpu_serial=$(vm_shell "$role-dpu" -- sudo cat /sys/class/dmi/id/product_serial)
    actual_dpu_arch=$(vm_shell "$role-dpu" -- uname -m)
  fi
  [[ $actual_dpu_serial == "${dpu_serial[$role]}" ]] || {
    printf 'FAIL: %s serial is %q, expected %s\n' "$role-dpu" "$actual_dpu_serial" "${dpu_serial[$role]}" >&2
    exit 1
  }
  arch_matches "$expected_host_arch" "$actual_dpu_arch" || {
    printf 'FAIL: %s architecture does not match expected %s\n' \
      "$role-dpu" "$expected_host_arch" >&2
    exit 1
  }

  if host_system=$("$redfish_curl" "$role-host-bmc" "${host_bmc_ip[$role]}" \
      /redfish/v1/Systems/1 --fail --silent 2>/dev/null); then
    [[ $host_system == *'"PowerState":"On"'* ]] || { echo "FAIL: $role-host is not powered on" >&2; exit 1; }
  elif [[ $role != csc ]] && nico_owned "$role-host-bmc" "${host_bmc_ip[$role]}"; then
    echo "PASS: $role-host-bmc answers with NICo's credential (ingested); power not checked here"
  else
    echo "FAIL: $role-host-bmc Systems/1 does not answer" >&2
    exit 1
  fi
  # A DHS or DH DPU BMC on its factory password (before NICo's ingest rotates it) answers 403 outside AccountService,
  # as BlueField does, and serves AccountService; that is a healthy BMC awaiting ingest.
  dpu_system=$("$redfish_curl" "$role-dpu-bmc" "${dpu_bmc_ip[$role]}" \
    /redfish/v1/Systems/Bluefield --silent --show-error --write-out '\n%{http_code}')
  dpu_code=${dpu_system##*$'\n'}
  if [[ $role != csc && $dpu_code == 403 ]] && [[ $("$redfish_curl" "$role-dpu-bmc" "${dpu_bmc_ip[$role]}" \
      /redfish/v1/AccountService/Accounts --silent --output /dev/null --write-out '%{http_code}') == 200 ]]; then
    echo "PASS: $role-dpu-bmc is on its factory password (NICo's ingest rotates it)"
  elif [[ $role != csc && $dpu_code == 401 ]] && nico_owned "$role-dpu-bmc" "${dpu_bmc_ip[$role]}"; then
    echo "PASS: $role-dpu-bmc answers with NICo's credential (ingested); power not checked here"
  else
    [[ $dpu_code == 200 && $dpu_system == *'"PowerState":"On"'* ]] || {
      printf 'FAIL: %s Systems/Bluefield answered HTTP %s\n' "$role-dpu-bmc" "$dpu_code" >&2
      exit 1
    }
  fi

  echo "PASS: $role host=${host_serial[$role]} dpu=${dpu_serial[$role]}"
done

# DANTE topology: the fabric router serves EVPN and the outer host routes tenants to it.
if "$vm" inspect site-router >/dev/null 2>&1; then
  echo "CHECK: fabric router"
  [[ $(vm_shell site-router -- systemctl is-active dsx-fabric-router.service) == active ]] || {
    echo "FAIL: the fabric router service is not active" >&2
    exit 1
  }
  for prefix in 10.46.0.0/16 10.200.0.0/15; do
    ip route show "$prefix" | grep -q 'via 10.44.0.254 .*mtu 1450' || {
      echo "FAIL: the outer host has no route for $prefix via the fabric router" >&2
      exit 1
    }
  done
  # And the data hall and CSC NICo admin networks, which the DPF DPUs' HBN serves (two /25s each).
  for prefix in 10.45.0.0/25 10.45.0.128/25 10.44.4.0/25 10.44.4.128/25; do
    ip route show "$prefix" | grep -q 'via 10.44.0.254 .*mtu 1450' || {
      echo "FAIL: the outer host has no route for $prefix via the fabric router" >&2
      exit 1
    }
  done
  echo "PASS: fabric router"
fi

echo PASS
