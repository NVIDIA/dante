#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

[[ $# -ge 3 ]] || { echo "usage: $0 BMC IP PATH [CURL_OPTION...]" >&2; exit 2; }
readonly bmc=$1
readonly address=$2
readonly resource=$3
shift 3

case "$bmc:$address" in
  csc-host-bmc:10.44.1.14|csc-dpu-bmc:10.44.1.11|\
  dhs-host-bmc:10.44.1.24|dhs-dpu-bmc:10.44.1.21|\
  dh-host-bmc:10.45.1.34|dh-dpu-bmc:10.45.1.31) ;;
  dh2-host-bmc:10.45.1.44|dh2-dpu-bmc:10.45.1.41) ;;
  dh3-host-bmc:10.45.1.54|dh3-dpu-bmc:10.45.1.51) ;;
  *) echo "invalid BMC identity: $bmc $address" >&2; exit 2 ;;
esac
case "$resource" in /*) ;; *) echo "invalid Redfish path: $resource" >&2; exit 2 ;; esac

readonly config=${DSX_SITE_SECRETS_DIR:?DSX_SITE_SECRETS_DIR is required}/redfish.curl
readonly root=${DSX_SITE_ROOT:?DSX_SITE_ROOT is required}
readonly certificates="$root/certificates"
# The DHS and DH BMCs keep their factory credentials until NICo's ingest rotates them to the site credential.
case "$bmc" in
  dhs-host-bmc|dh-host-bmc|dh2-host-bmc) factory=factory_password ;;
  dhs-dpu-bmc|dh-dpu-bmc|dh2-dpu-bmc) factory=0penBmc ;;
  dh3-host-bmc) factory=factory_password ;;
  dh3-dpu-bmc) factory=0penBmc ;;
  *) factory= ;;
esac
# Every BMC's certificate names library-bmc and is verified against the copy capture-dsx-bmc-certificates.sh recorded;
# a stock DPU BMC (stock_dpu_bmc.units) carries the certificate the site put into its flash. Only its address
# differs: IP names the unit's bootstrap address, and the firmware may hold a NICo lease by now
# (dsx-stock-dpu-bmc-address.sh). The units are the setting, or what the deploy recorded when a hook calls this
# script by itself (stock-dpu-bmc-units.sh).
# shellcheck source=stock-dpu-bmc-units.sh
. "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/stock-dpu-bmc-units.sh"
readonly stock_units=" ${DSX_SITE_STOCK_DPU_BMC_UNITS:-} "
current=$address
if [[ $bmc == *-dpu-bmc && $stock_units == *" ${bmc%-dpu-bmc} "* ]]; then
  current=$("$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/dsx-stock-dpu-bmc-address.sh" "$bmc")
fi
readonly origin=https://library-bmc
readonly identity=(--cacert "$certificates/$bmc.pem" --noproxy library-bmc --resolve "library-bmc:443:$current")
bmc_curl() {
  sudo -n curl "${identity[@]}" "$@"
}
# DSX_REDFISH_CONFIG names another curl config with the credential to use (check-dsx-new-hardware-contracts.sh's
# one-time DPU BMC password).
if [[ -n ${DSX_REDFISH_CONFIG:-} ]]; then
  [[ -f $DSX_REDFISH_CONFIG && ! -L $DSX_REDFISH_CONFIG ]] || { echo "invalid DSX_REDFISH_CONFIG" >&2; exit 2; }
  bmc_curl --config "$DSX_REDFISH_CONFIG" "$@" "$origin$resource"
  exit
fi
if [[ -n $factory ]] && [[ $(bmc_curl --config "$config" --silent --output /dev/null \
    --write-out '%{http_code}' "$origin/redfish/v1/Systems") == 401 ]]; then
  printf 'user = "root:%s"\n' "$factory" | bmc_curl --config - "$@" "$origin$resource"
  exit
fi
exec sudo -n curl \
  --config "$config" \
  "${identity[@]}" \
  "$@" "$origin$resource"
