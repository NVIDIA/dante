#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Install and start dsx-bmc-reset-network.service on every BMC guest.
#
# A real BMC restarts on a factory reset and asks for DHCP again. A controller that withholds DHCP from a BMC it has
# just reset (NICo's decommission does) waits for that request. bmc-mock's VM backend restores only the BMC's own
# state, so the service models the network side: see dsx-bmc-reset-network.sh. It acts only while the BMC NIC is on
# DHCP, which is after handoff-dsx-dhcp.sh relay; on the bootstrap static addresses a factory reset changes nothing
# on the network. Rerunning is safe.
set -Eeuo pipefail

readonly assets=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly bmcs=(
  csc-host-bmc csc-dpu-bmc
  dhs-host-bmc dhs-dpu-bmc
  dh-host-bmc dh-dpu-bmc
  dh2-host-bmc dh2-dpu-bmc
  dh3-host-bmc dh3-dpu-bmc
)
# DSX_SITE_ROLES limits a rerun to some units (e.g. "dhs" after recreating it).
readonly roles=" ${DSX_SITE_ROLES:-csc dhs dh dh2 dh3} "
selected() { [[ $roles == *" ${1%%-*} "* ]]; }

# install_file BMC SOURCE DESTINATION MODE: replace DESTINATION in the guest with SOURCE, atomically.
install_file() {
  local bmc=$1 source=$2 destination=$3 mode=$4
  "$vm" shell "$bmc" -- sudo sh -c "
    set -eu
    temporary=\$(mktemp '$destination.XXXXXX')
    trap 'rm -f -- \"\$temporary\"' EXIT
    cat >\"\$temporary\"
    [ -s \"\$temporary\" ]
    chmod $mode \"\$temporary\"
    mv -f -- \"\$temporary\" '$destination'" <"$source"
}

for bmc in "${bmcs[@]}"; do
  selected "$bmc" || continue
  install_file "$bmc" "$assets/dsx-bmc-reset-network.sh" /usr/local/libexec/dsx-bmc-reset-network 0755
  install_file "$bmc" "$assets/dsx-bmc-reset-network.service" /etc/systemd/system/dsx-bmc-reset-network.service 0644
  "$vm" shell "$bmc" -- sudo sh -c '
    set -eu
    systemctl daemon-reload
    systemctl enable --quiet dsx-bmc-reset-network.service
    systemctl restart dsx-bmc-reset-network.service
    systemctl is-active --quiet dsx-bmc-reset-network.service' </dev/null || {
    echo "dsx-bmc-reset-network.service did not start: $bmc" >&2
    "$vm" shell "$bmc" -- sudo journalctl -u dsx-bmc-reset-network.service --no-pager -n 20 >&2 </dev/null || true
    exit 1
  }
  printf 'PASS %s dsx-bmc-reset-network started\n' "$bmc"
done
