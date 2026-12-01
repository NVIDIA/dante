// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"github.com/google/uuid"
	"testing"
)

func TestDPUHTTPBootUsesItsOwnDHCPIdentity(t *testing.T) {
	equipment := map[string]any{"label": "dpu-1"}
	nic := map[string]any{"id": "host", "kind": "boot", "mac": "02:00:00:00:00:01", "assignment": map[string]any{"type": "static", "address": "198.20.32.1"}, "pxe": map[string]any{"boot_script_url_template": "http://operator-pxe/boot?buildarch={buildarch}"}}
	prepareDPUHTTPBoot(equipment, nic)
	assignment, pxe := obj(nic["assignment"]), obj(nic["pxe"])
	if assignment["type"] != "dhcp" || assignment["require_lease"] != true || assignment["requested_address"] != "198.20.32.1" {
		t.Fatal("DPU requires an actual requested DHCP lease")
	}
	if pxe["boot_method"] != "http" || pxe["enabled"] != true || pxe["architecture_code"] != 11 || pxe["buildarch"] != "arm64" {
		t.Fatal("missing DPU HTTP boot identity")
	}
	if _, err := uuid.Parse(str(pxe["uuid"])); err != nil {
		t.Fatal(err)
	}
	if pxe["boot_script_url_template"] != "http://operator-pxe/boot?buildarch={buildarch}" {
		t.Fatal("operator boot endpoint lost")
	}
	options := array(equipment["boot_options"])
	if len(options) != 1 || obj(options[0])["system"] != "Bluefield" {
		t.Fatal("DPU boot option must identify its own system")
	}
	ref := obj(obj(options[0])["interface"])
	if ref["equipment"] != "dpu-1" || ref["id"] != "host" {
		t.Fatal("boot option points at another device")
	}
	equipment["management_interfaces"] = []any{nic}
	mac, ip := interfaceIdentity(equipment, "boot")
	if mac != "02:00:00:00:00:01" || ip != "198.20.32.1" {
		t.Fatal("requested source identity lost")
	}
}

func TestGB200HostBootHasOnePhysicalPFOwner(t *testing.T) {
	host := map[string]any{"label": "host-1", "type": "gb200-compute-tray", "attachments": []any{map[string]any{"kind": "pcie_card", "equipment": "dpu-1"}}, "management_interfaces": []any{
		map[string]any{"id": "bmc", "kind": "bmc", "mac": "02:00:00:00:00:01"},
		map[string]any{"id": "host", "kind": "boot", "mac": "02:00:00:00:00:02", "assignment": map[string]any{"type": "static", "address": "10.224.32.6"}},
	}}
	dpu := map[string]any{"label": "dpu-1", "type": "bluefield-dpu", "management_interfaces": []any{map[string]any{"id": "host", "kind": "boot", "mac": "02:00:00:00:00:03", "assignment": map[string]any{"type": "dhcp", "requested_address": "198.20.32.1"}}}}
	equipment := []any{host, dpu}
	if err := prepareGB200HostBoot(equipment, map[string]bool{"host-1": true, "dpu-1": true}); err != nil {
		t.Fatal(err)
	}
	if len(array(host["management_interfaces"])) != 1 {
		t.Fatal("host-facing PF must have one physical owner")
	}
	options := array(host["boot_options"])
	ref := obj(obj(options[0])["interface"])
	if ref["equipment"] != "dpu-1" || ref["id"] != "host-pf" {
		t.Fatal("host firmware must reference attached DPU PF")
	}
	var pf map[string]any
	seen := map[string]bool{}
	for _, raw := range equipment {
		for _, n := range array(obj(raw)["management_interfaces"]) {
			nic := obj(n)
			mac := str(nic["mac"])
			if seen[mac] {
				t.Fatal("physical MAC duplicated")
			}
			seen[mac] = true
			if nic["id"] == "host-pf" {
				pf = nic
			}
		}
	}
	if pf == nil || pf["mac"] != "02:00:00:00:00:02" || obj(pf["assignment"])["address"] != "10.224.32.6" {
		t.Fatal("moving the PF changed its declared source identity")
	}
}
