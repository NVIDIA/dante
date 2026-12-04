#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Sourced by the site scripts that treat a DPF unit differently when its DPU BMC runs stock BlueField-3 BMC firmware
# (the stock_dpu_bmc.units setting, DSX_SITE_STOCK_DPU_BMC_UNITS: space-separated unit names). A stock BMC is a real
# BMC: DPF and NICo reach it at its own address, nothing on the outer host answers for it, and no site script holds
# its credentials. With the setting empty, the default, every function here says "not stock".

# stock_dpu_bmc_units: print the configured units, one per line; fail on a name that is not a DPF unit.
stock_dpu_bmc_units() {
  local unit
  for unit in ${DSX_SITE_STOCK_DPU_BMC_UNITS:-}; do
    case "$unit" in
      dhs|dh|dh2|dh3) printf '%s\n' "$unit" ;;
      *) echo "stock_dpu_bmc.units: $unit is not a DPF unit (dhs, dh, dh2, dh3)" >&2; return 1 ;;
    esac
  done
}

# stock_dpu_bmc_unit UNIT: true when UNIT's DPU BMC runs stock firmware.
stock_dpu_bmc_unit() {
  local unit
  for unit in ${DSX_SITE_STOCK_DPU_BMC_UNITS:-}; do
    [[ $unit != "$1" ]] || return 0
  done
  return 1
}

# stock_dpu_bmc_service_root BMC ADDRESS MAC: check that a Redfish service answers at ADDRESS and that ADDRESS is at
# the BMC's own MAC on the OOB network. The request carries no credential, so the answer is trusted for nothing but
# "a Redfish service is here"; that is why the certificate is not verified. The site holds no credential for a stock
# BMC (its factory account must stay untouched for NICo's ingest), so the authenticated contracts are NICo's to check.
stock_dpu_bmc_service_root() {
  local bmc=$1 address=$2 mac=$3 body seen
  body=$(curl --insecure --silent --show-error --max-time 30 --retry 5 --retry-delay 5 --retry-all-errors \
    --fail "https://$address/redfish/v1") || { echo "FAIL: $bmc: no Redfish service at $address" >&2; return 1; }
  python3 -c 'import json, sys
root = json.load(sys.stdin)
sys.exit(0 if isinstance(root, dict) and root.get("RedfishVersion") and "Managers" in root else 1)' <<<"$body" ||
    { echo "FAIL: $bmc: $address did not answer with a Redfish service root" >&2; return 1; }
  seen=$(ip neigh show "$address" | awk '{for (i = 1; i < NF; i++) if ($i == "lladdr") {print tolower($(i + 1)); exit}}')
  [[ $seen == "${mac,,}" ]] ||
    { echo "FAIL: $bmc: $address is at ${seen:-no MAC}, not the BMC's $mac" >&2; return 1; }
}
