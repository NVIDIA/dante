#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -Eeuo pipefail

# Copies the outer host's first administrator SSH key (the operator's authorized_keys) to each host guest's vm user,
# so that an administrator can SSH from the outer host into the guests. Without such a key there is nothing to copy.
readonly vm=$HOME/vm
readonly outer_authorized_keys=$HOME/.ssh/authorized_keys
# shellcheck source=dsx-parallel.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/dsx-parallel.sh"

if [[ ! -s $outer_authorized_keys || -L $outer_authorized_keys ]]; then
  echo "SKIP endpoint bootstrap: $outer_authorized_keys has no administrator key"
  exit 0
fi
admin_key=$(awk '
  {
    for (i = 1; i < NF; i++) {
      if ($i ~ /^(ssh-ed25519|ssh-rsa|ecdsa-sha2-|sk-)/) {
        print $i " " $(i + 1)
        exit
      }
    }
  }
' "$outer_authorized_keys")
[[ -n $admin_key ]]

# DSX_SITE_ROLES limits a rerun to some units (e.g. "dhs" after recreating it).
readonly roles=" ${DSX_SITE_ROLES:-csc dhs dh dh2 dh3} "
selected() { [[ $roles == *" ${1%%-*} "* ]]; }
# Each host gets the key by itself, so the hosts are done in parallel.
bootstrap() {
  local guest=$1
  # Blank hosts (DANTE topology) have no OS or vm account until NICo installs one.
  [[ $("$vm" inspect "$guest" | python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])') != \
    nico-local/blank-host ]] || return 0
  printf '%s\n' "$admin_key" | "$vm" shell "$guest" -- sudo sh -c '
    set -eu
    IFS= read -r key
    case "$key" in
      ssh-ed25519\ *|ssh-rsa\ *|ecdsa-sha2-*\ *|sk-*\ *) ;;
      *) exit 1 ;;
    esac
    install -d -o vm -g vm -m 0700 /home/vm/.ssh
    authorized_keys=/home/vm/.ssh/authorized_keys
    test ! -L "$authorized_keys"
    pending=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
    trap '\''rm -f -- "$pending"'\'' EXIT
    if test -f "$authorized_keys"; then
      cat "$authorized_keys" >"$pending"
    fi
    if ! grep -qxF "$key" "$pending"; then
      printf "%s\n" "$key" >>"$pending"
    fi
    chown vm:vm "$pending"
    chmod 0600 "$pending"
    mv -f -- "$pending" "$authorized_keys"
    sync
    trap - EXIT
  '
  echo "PASS endpoint bootstrap $guest"
}

hosts=()
for guest in csc-host dhs-host dh-host dh2-host dh3-host; do
  if selected "$guest"; then
    hosts+=("$guest")
  fi
done
dsx_parallel bootstrap ${hosts[@]+"${hosts[@]}"}

unset admin_key
