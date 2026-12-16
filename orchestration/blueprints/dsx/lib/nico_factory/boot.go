// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"fmt"
	"github.com/google/uuid"
)

// A BlueField's own HTTP boot identity is distinct from its host-facing PF.
// The simulator's internal DHCP lease is not NICo DHCP discovery evidence.
func prepareDPUHTTPBoot(equipment map[string]any, nic map[string]any) {
	address := str(obj(nic["assignment"])["address"])
	nic["assignment"] = map[string]any{"type": "dhcp", "requested_address": address, "require_lease": true, "vendor_class": "HTTPClient:Arch:00011:UNDI:002001"}
	pxe := obj(nic["pxe"])
	if pxe == nil {
		pxe = map[string]any{}
	}
	pxe["enabled"], pxe["boot_method"], pxe["architecture_code"] = true, "http", 11
	pxe["buildarch"], pxe["undi_major"], pxe["undi_minor"] = "arm64", 2, 1
	pxe["uuid"] = uuid.NewSHA1(uuid.NameSpaceOID, []byte("dante-dpu-boot:"+str(equipment["label"]))).String()
	pxe["product"], pxe["client_ip_source"] = str(equipment["label"]), "assigned_ip"
	nic["pxe"] = pxe
	equipment["boot_options"] = []any{map[string]any{"system": "Bluefield", "interface": map[string]any{"equipment": equipment["label"], "id": nic["id"]}, "method": "uefi_http_v4"}}
}

// The host-visible PF belongs to the attached DPU. Keep that MAC declared once
// and point the host's firmware boot option at the physical interface.
func prepareGB200HostBoot(equipment []any, selected map[string]bool) error {
	declared := map[string]map[string]any{}
	for _, raw := range equipment {
		e := obj(raw)
		if selected[str(e["label"])] {
			declared[str(e["label"])] = e
		}
	}
	for label, host := range declared {
		if host["type"] != "gb200-compute-tray" || len(array(host["attachments"])) == 0 {
			continue
		}
		attachments := array(host["attachments"])
		if len(attachments) != 1 {
			return fmt.Errorf("GB200 HTTP boot requires one explicit host-facing DPU: %s", label)
		}
		attachment := obj(attachments[0])
		dpu := declared[str(attachment["equipment"])]
		if attachment["kind"] != "pcie_card" || dpu["type"] != "bluefield-dpu" {
			return fmt.Errorf("GB200 HTTP boot requires a selected attached BlueField: %s", label)
		}
		kept := []any{}
		var pf map[string]any
		for _, raw := range array(host["management_interfaces"]) {
			nic := obj(raw)
			if nic["kind"] == "boot" {
				if pf != nil {
					return fmt.Errorf("ambiguous host-facing PF: %s", label)
				}
				pf = nic
			} else {
				kept = append(kept, raw)
			}
		}
		if pf == nil {
			return fmt.Errorf("missing prepared host-facing PF: %s", label)
		}
		for _, raw := range array(dpu["management_interfaces"]) {
			if obj(raw)["id"] == "host-pf" {
				return fmt.Errorf("host-facing PF already declared: %s", label)
			}
		}
		pf["id"] = "host-pf"
		dpu["management_interfaces"] = append(array(dpu["management_interfaces"]), pf)
		host["management_interfaces"] = kept
		host["boot_options"] = []any{map[string]any{"system": "HGX_Baseboard_0", "interface": map[string]any{"equipment": dpu["label"], "id": "host-pf"}, "method": "uefi_http_v4"}}
	}
	return nil
}
