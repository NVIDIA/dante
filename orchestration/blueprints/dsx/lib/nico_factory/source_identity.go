// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"fmt"
	"net"
	"net/netip"
)

// sourceIdentity resolves the authored host PF or the DPU's own boot interface.
// Explicit System boot options take precedence over the legacy single-NIC model.
func sourceIdentity(equipment map[string]any, declared map[string]map[string]any) (mac, ip string, err error) {
	label := str(equipment["label"])
	system := ""
	switch equipment["type"] {
	case "gb200-compute-tray":
		system = "HGX_Baseboard_0"
	case "bluefield-dpu":
		system = "Bluefield"
	}
	var option map[string]any
	for _, raw := range array(equipment["boot_options"]) {
		candidate := obj(raw)
		if system != "" && candidate["system"] == system {
			if option != nil {
				return "", "", fmt.Errorf("multiple source boot options for %s", label)
			}
			option = candidate
		}
	}
	owner := equipment
	interfaceID := ""
	if option != nil {
		if option["method"] != "uefi_http_v4" {
			return "", "", fmt.Errorf("unsupported source boot method for %s", label)
		}
		ref := obj(option["interface"])
		owner = declared[str(ref["equipment"])]
		interfaceID = str(ref["id"])
		if owner == nil || interfaceID == "" || owner["enabled"] == false {
			return "", "", fmt.Errorf("missing or disabled source boot interface for %s", label)
		}
		if system == "Bluefield" && owner["label"] != label {
			return "", "", fmt.Errorf("DPU source must use its own boot interface: %s", label)
		}
		if system == "HGX_Baseboard_0" {
			attached := 0
			for _, raw := range array(equipment["attachments"]) {
				a := obj(raw)
				if a["kind"] == "pcie_card" && a["equipment"] == owner["label"] {
					attached++
				}
			}
			if owner["type"] != "bluefield-dpu" || attached != 1 {
				return "", "", fmt.Errorf("host source must use its attached DPU boot interface: %s", label)
			}
		}
	}
	var selected map[string]any
	for _, raw := range array(owner["management_interfaces"]) {
		nic := obj(raw)
		if (option == nil && nic["kind"] == "boot") || (option != nil && nic["id"] == interfaceID) {
			if selected != nil {
				return "", "", fmt.Errorf("ambiguous source boot interface for %s", label)
			}
			selected = nic
		}
	}
	if selected == nil || selected["kind"] != "boot" {
		return "", "", fmt.Errorf("source boot interface is missing or not kind boot for %s", label)
	}
	parsed, parseErr := net.ParseMAC(str(selected["mac"]))
	if parseErr != nil || len(parsed) != 6 {
		return "", "", fmt.Errorf("invalid source MAC for %s", label)
	}
	assignment := obj(selected["assignment"])
	switch assignment["type"] {
	case "static":
		ip = str(assignment["address"])
	case "dhcp":
		ip = str(assignment["requested_address"])
	default:
		return "", "", fmt.Errorf("source boot interface requires a declared address for %s", label)
	}
	address, parseErr := netip.ParseAddr(ip)
	if parseErr != nil || !address.Is4() || address.IsUnspecified() || address.IsMulticast() {
		return "", "", fmt.Errorf("invalid source address for %s", label)
	}
	return parsed.String(), address.String(), nil
}
