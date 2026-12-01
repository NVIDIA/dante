// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
)

const firmwareCollection = "/redfish/v1/UpdateService/FirmwareInventory"

// Captured workshop BF3 baseline from NVIDIA/libredfish v0.47.3 nvidia_dpu.
// This inventory models a device delivered with these versions installed.
// Upstream firmware inventories and update operations remain authoritative.
var bf3Baseline = []struct{ name, version string }{
	{"BMC_Firmware", "BF-24.10-10"},
	{"Bluefield_FW_ERoT", "00.02.0182.0000_n02"},
	{"DPU_NIC", simulatorruntime.WorkshopBF3NICFirmware},
	{"DPU_UEFI", "4.9.0-46-g7e3911bd4d"},
}

func bf3Profile(id Identity) bool {
	return id.Kind == "bluefield-dpu" && id.ProductName == "BlueField-3 SmartNIC Main Card"
}
func bf3FirmwareMember(path string, id Identity) (map[string]any, bool) {
	if !bf3Profile(id) || !strings.HasPrefix(path, firmwareCollection+"/") {
		return nil, false
	}
	for _, f := range bf3Baseline {
		if path == firmwareCollection+"/"+f.name {
			version := f.version
			if id.dpfProvisioning && f.name == "BMC_Firmware" {
				// The DPF fixture ships with the same BMC revision as the vmctl BF3.
				version = "BF-25.10-24"
			}
			return map[string]any{"@odata.id": path, "@odata.type": "#SoftwareInventory.v1_4_0.SoftwareInventory", "Id": f.name, "Name": f.name, "Version": version, "Updateable": false, "Description": "DSX OS Sim modeled BlueField-3 workshop firmware baseline"}, true
		}
	}
	return nil, false
}
