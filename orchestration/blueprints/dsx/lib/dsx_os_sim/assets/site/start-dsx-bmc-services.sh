#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Start the NICo BMC service on every BMC guest, then wait for its self-signed certificate.
#
# DANTE's BMC first boot enables vm-nico-bmc.service only after it finds exactly one egress interface beside the BMC
# NIC, which DANTE's lab BMCs have. dsx-site's BMCs have only their OOB NIC (configure-dsx-site-network.sh addresses
# it), so first boot stops before enabling the service. Enable and start it here, so it also starts after a BMC
# reboot. run-bmc.sh writes the BMC's certificate (BMC_TLS_CERTIFICATE=self-signed) before it starts bmc-mock, and
# capture-dsx-bmc-certificates.sh reads it next. Rerunning is safe.
set -euo pipefail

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
selected() { [[ $1 != dh-dpu-bmc || -z ${DSX_SITE_DH_BMC_FIRMWARE:-} ]] && [[ $roles == *" ${1%%-*} "* ]]; }

for bmc in "${bmcs[@]}"; do
  selected "$bmc" || continue
  "$vm" shell "$bmc" -- sudo systemctl enable --now --quiet vm-nico-bmc.service
done
for bmc in "${bmcs[@]}"; do
  selected "$bmc" || continue
  ready=0
  for attempt in {1..60}; do
    if "$vm" shell "$bmc" -- sudo test -s /var/lib/nico-bmc/tls/tls.crt; then
      ready=1
      break
    fi
    sleep 2
  done
  [[ $ready == 1 ]] || {
    echo "BMC certificate was not written: $bmc" >&2
    "$vm" shell "$bmc" -- sudo journalctl -u vm-nico-bmc.service --no-pager -n 40 >&2 || true
    exit 1
  }
  printf 'PASS %s vm-nico-bmc started\n' "$bmc"
done
