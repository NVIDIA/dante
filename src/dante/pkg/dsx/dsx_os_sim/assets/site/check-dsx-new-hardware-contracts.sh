#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly redfish_curl=${DSX_SITE_OPERATOR_HOME:-$HOME}/dsx-redfish-curl.sh
readonly roles=(csc dhs dh dh2 dh3)
declare -A host_bmc_ip=([csc]=10.44.1.14 [dhs]=10.44.1.24 [dh]=10.45.1.34 [dh2]=10.45.1.44 [dh3]=10.45.1.54)
declare -A dpu_bmc_ip=([csc]=10.44.1.11 [dhs]=10.44.1.21 [dh]=10.45.1.31 [dh2]=10.45.1.41 [dh3]=10.45.1.51)
declare -A host_system_nic_mac=([csc]=02:00:00:01:00:02 [dhs]=02:00:00:02:00:02 [dh]=02:00:00:03:00:02 [dh2]=02:00:00:04:00:02 [dh3]=02:00:00:05:00:02)
declare -A host_bmc_mac=([csc]=02:00:00:01:00:04 [dhs]=02:00:00:02:00:04 [dh]=02:00:00:03:00:04 [dh2]=02:00:00:04:00:04 [dh3]=02:00:00:05:00:04)
declare -A dpu_system_nic_mac=([csc]=02:00:00:01:00:03 [dhs]=02:00:00:02:00:03 [dh]=02:00:00:03:00:03 [dh2]=02:00:00:04:00:03 [dh3]=02:00:00:05:00:03)
declare -A dpu_bmc_mac=([csc]=02:00:00:01:00:01 [dhs]=02:00:00:02:00:01 [dh]=02:00:00:03:00:01 [dh2]=02:00:00:04:00:01 [dh3]=02:00:00:05:00:01)

json_value() {
  python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"
}

redfish_value() {
  "$redfish_curl" "$1" "$2" "$3" --fail --silent --show-error | json_value "$4"
}

for role in "${roles[@]}"; do
  hip=${host_bmc_ip[$role]}
  dip=${dpu_bmc_ip[$role]}

  test "$(redfish_value "$role-host-bmc" "$hip" /redfish/v1/Systems/1/EthernetInterfaces/DA000000 MACAddress)" = "${host_system_nic_mac[$role]}"
  test "$(redfish_value "$role-host-bmc" "$hip" /redfish/v1/Managers/1/EthernetInterfaces/1 MACAddress)" = "${host_bmc_mac[$role]}"
  test "$(redfish_value "$role-dpu-bmc" "$dip" /redfish/v1/Systems/Bluefield/EthernetInterfaces/oob_net0 MACAddress)" = "${dpu_system_nic_mac[$role]}"
  test "$(redfish_value "$role-dpu-bmc" "$dip" /redfish/v1/Managers/Bluefield_BMC/EthernetInterfaces/eth0 MACAddress)" = "${dpu_bmc_mac[$role]}"
  printf 'PASS %s NIC discovery\n' "$role"

  system=$("$redfish_curl" "$role-dpu-bmc" "$dip" /redfish/v1/Systems/Bluefield --fail --silent --show-error)
  oem=$("$redfish_curl" "$role-dpu-bmc" "$dip" /redfish/v1/Systems/Bluefield/Oem/Nvidia --fail --silent --show-error)
  firmware=$("$redfish_curl" "$role-dpu-bmc" "$dip" \
    /redfish/v1/UpdateService/FirmwareInventory/BMC_Firmware \
    --fail --silent --show-error)
  grep -q 'BlueField-3' <<<"$system"
  grep -q '"DpuMode"' <<<"$oem"
  grep -q 'BF-25.10-24' <<<"$firmware"
  code=$("$redfish_curl" "$role-dpu-bmc" "$dip" \
    /redfish/v1/Systems/Bluefield/Oem/Nvidia/Actions/HostRshim.Set \
    --silent --show-error --output /dev/null --write-out '%{http_code}' \
    --request POST --header 'Content-Type: application/json' --data '{}')
  test "$code" = 200
  "$redfish_curl" "$role-dpu-bmc" "$dip" /redfish/v1/UpdateService/FirmwareInventory \
    --fail --silent --show-error >/dev/null
  printf 'PASS %s BF3 identity/firmware/DpuMode/HostRshim\n' "$role"

  code=$("$redfish_curl" "$role-dpu-bmc" "$dip" \
    /redfish/v1/Managers/Bluefield_BMC/Actions/Manager.ResetToDefaults \
    --silent --show-error \
    --output /dev/null --write-out '%{http_code}' --request POST \
    --header 'Content-Type: application/json' \
    --data '{"ResetToDefaultsType":"ResetAll"}')
  test "$code" = 204
  printf 'PASS %s DPU-BMC ResetToDefaults\n' "$role"
done

sudo grep -q 'DHCPOFFER.*10\.45\.1\..*02:00:00:03:fe:03' /var/log/dsx-pxe.log
sudo grep -q 'DHCPACK.*10\.45\.1\..*02:00:00:03:fe:03' /var/log/dsx-pxe.log
sudo grep -q 'sent /var/lib/dsx-pxe/boot.ipxe' /var/log/dsx-pxe.log
printf 'PASS DH firmware DHCP/PXE/TFTP consumption\n'
