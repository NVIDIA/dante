// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

// Keep native REST routing profiles available for optional FNN exercises.
// The default course uses Ethernet Virtualizer without shared-underlay leaks.
const workshopFNNTOML = `
[pools.external-vpc-vni]
type = "integer"
ranges = [{ start = "3000", end = "3999" }]
[fnn]
use_vpc_vrf_loopback = false
[fnn.routing_profiles.EXTERNAL]
internal = false
access_tier = 2
route_target_imports = []
route_targets_on_exports = []
leak_default_route_from_underlay = false
leak_tenant_host_routes_to_underlay = false
[fnn.routing_profiles.INTERNAL]
internal = true
access_tier = 1
route_target_imports = []
route_targets_on_exports = []
leak_default_route_from_underlay = false
leak_tenant_host_routes_to_underlay = false
[fnn.routing_profiles.PRIVILEGED_INTERNAL]
internal = true
access_tier = 0
route_target_imports = []
route_targets_on_exports = []
leak_default_route_from_underlay = false
leak_tenant_host_routes_to_underlay = false
`

// The reduced workshop starts at the captured BlueField-3 firmware baseline in
// NVIDIA/libredfish v0.47.3 (8f0eb0ed25955d9ba486b8c495f0adf9a85a8e7a),
// tests/mockups/nvidia_dpu. This explicit simulator profile contains only BF3
// devices; its native dpu_models map replaces the default BF2/BF3 catalog.
// No firmware upload or installation result is synthesized by this policy.
const workshopBlueField3FirmwareTOML = `
[dpu_config]
dpu_nic_firmware_update_versions = ["32.43.1008"]
[dpu_config.dpu_models.bluefield3]
vendor = "Nvidia"
model = "BlueField-3 SmartNIC Main Card"
ordering = ["bmc", "cec"]
explicit_start_needed = false
[dpu_config.dpu_models.bluefield3.components.bmc]
current_version_reported_as = "^BMC_Firmware$"
known_firmware = [{ version = "BF-24.10-10", default = true }]
[dpu_config.dpu_models.bluefield3.components.cec]
current_version_reported_as = "^Bluefield_FW_ERoT$"
known_firmware = [{ version = "00.02.0182.0000_n02", default = true }]
[dpu_config.dpu_models.bluefield3.components.nic]
current_version_reported_as = "^DPU_NIC$"
known_firmware = [{ version = "32.43.1008", default = true }]
[dpu_config.dpu_models.bluefield3.components.uefi]
current_version_reported_as = "^DPU_UEFI$"
known_firmware = [{ version = "4.9.0-46-g7e3911bd4d", default = true }]
`
