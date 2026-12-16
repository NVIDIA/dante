// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"os"
	"path/filepath"
	"testing"
)

func canonicalSourceEquipment() (map[string]any, map[string]any) {
	option := func(system, owner, id string) []any {
		return []any{map[string]any{"system": system, "interface": map[string]any{"equipment": owner, "id": id}, "method": "uefi_http_v4"}}
	}
	nic := func(id, kind, mac, address string) map[string]any {
		return map[string]any{"id": id, "kind": kind, "mac": mac, "assignment": map[string]any{"type": "static", "address": address}}
	}
	host := map[string]any{"label": "host-z", "type": "gb200-compute-tray", "container": "rack-z", "attachments": []any{map[string]any{"kind": "pcie_card", "slot": "1", "equipment": "dpu-z"}}, "boot_options": option("HGX_Baseboard_0", "dpu-z", "hostpf0"), "management_interfaces": []any{nic("bmc", "bmc", "02:00:00:00:01:01", "198.18.32.1")}, "hardware_identity": []any{map[string]any{"kind": "system", "resource_id": "HGX_Baseboard_0", "serial_number": "HOST-Z"}}, "protocols": []any{map[string]any{"type": "Redfish", "address": "0.0.0.0", "port": 17000}}}
	dpu := map[string]any{"label": "dpu-z", "type": "bluefield-dpu", "container": "rack-z", "boot_options": option("Bluefield", "dpu-z", "oob"), "management_interfaces": []any{nic("bmc", "bmc", "02:00:00:00:02:01", "198.18.32.2"), nic("hostpf0", "boot", "02:00:00:00:01:02", "10.224.0.5"), map[string]any{"id": "oob", "kind": "boot", "mac": "02:00:00:00:02:02", "assignment": map[string]any{"type": "dhcp", "requested_address": "198.20.0.1", "require_lease": true}}}, "hardware_identity": []any{map[string]any{"kind": "system", "resource_id": "Bluefield", "serial_number": "DPU-Z"}}, "protocols": []any{map[string]any{"type": "Redfish", "address": "0.0.0.0", "port": 17001}}}
	return host, dpu
}

func TestCanonicalHostAndDPUEnrollmentUseSelectedPhysicalSources(t *testing.T) {
	host, dpu := canonicalSourceEquipment()
	equipment := []any{map[string]any{"label": "rack-z", "type": "gb200-nvl72-rack"}, host, dpu}
	selected := map[string]bool{"rack-z": true, "host-z": true, "dpu-z": true}
	records := []nico.ExpectedResourceSpec{{Kind: nico.ExpectedMachineResource, ManagementMAC: "02:00:00:00:01:01", Desired: map[string]any{"name": "host-z", "chassisSerialNumber": "HOST-Z"}}}
	if err := attachExpectedDPUs(equipment, selected, records, true); err != nil {
		t.Fatal(err)
	}
	nics := array(records[0].Desired["interfaces"])
	if len(nics) != 3 || obj(nics[1])["macAddress"] != "02:00:00:00:02:02" || obj(nics[2])["macAddress"] != "02:00:00:00:01:02" || obj(nics[2])["fixedIp"] != "10.224.0.5" {
		t.Fatal("canonical physical interface ownership was not preserved in expected NIC declarations")
	}
	r := request()
	r.Workspace = t.TempDir()
	r.DatasetFile = "canonical.json"
	payload, err := json.Marshal(map[string]any{"name": "canonical physical pair", "equipment": equipment})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(r.Workspace, r.DatasetFile), payload, 0600); err != nil {
		t.Fatal(err)
	}
	dataset, err := api.ReadDataset(r.Workspace, r.DatasetFile)
	if err != nil {
		t.Fatal(err)
	}
	sim := stratumsim.Result{Name: "stratum", Namespace: "other-sim", EndpointMode: "pod-ports", DatasetSHA256: dataset.SHA256, Devices: []stratumsim.Device{{Label: "host-z", Type: "gb200-compute-tray", BMC: &stratumsim.Endpoint{Ports: []stratumsim.Port{{TargetPort: 17000}}}}, {Label: "dpu-z", Type: "bluefield-dpu", BMC: &stratumsim.Endpoint{Ports: []stratumsim.Port{{TargetPort: 17001}}}}}}
	client := Client{RPC: fakeRPC(records)}
	plan, err := client.makePlan(context.Background(), r, sim)
	if err != nil {
		t.Fatal(err)
	}
	byLabel := map[string]device{}
	for _, d := range plan.Devices {
		byLabel[d.Label] = d
	}
	if byLabel["host-z"].HostMAC != "02:00:00:00:01:02" || byLabel["host-z"].HostIP != "10.224.0.5" || byLabel["dpu-z"].HostMAC != "02:00:00:00:02:02" || byLabel["dpu-z"].HostIP != "198.20.0.1" {
		t.Fatal("native source plan confused the host PF with DPU OOB")
	}
}

func TestSourceIdentityRejectsAmbiguousOrUnownedBootReferences(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any, map[string]any)
	}{
		{"duplicate own boot without explicit selection", func(_ map[string]any, d map[string]any) { delete(d, "boot_options") }},
		{"host selects itself", func(h map[string]any, _ map[string]any) {
			obj(obj(array(h["boot_options"])[0])["interface"])["equipment"] = "host-z"
		}},
		{"DPU selects host", func(_ map[string]any, d map[string]any) {
			obj(obj(array(d["boot_options"])[0])["interface"])["equipment"] = "host-z"
		}},
		{"duplicate option", func(h map[string]any, _ map[string]any) {
			h["boot_options"] = append(array(h["boot_options"]), array(h["boot_options"])[0])
		}},
		{"unaddressed source", func(_ map[string]any, d map[string]any) {
			obj(array(d["management_interfaces"])[1])["assignment"] = map[string]any{"type": "none"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := canonicalSourceEquipment()
			tc.change(h, d)
			declared := map[string]map[string]any{"host-z": h, "dpu-z": d}
			_, _, hostErr := sourceIdentity(h, declared)
			_, _, dpuErr := sourceIdentity(d, declared)
			if hostErr == nil && dpuErr == nil {
				t.Fatal("accepted ambiguous, unowned or unaddressed source")
			}
		})
	}
}
