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

func TestSwitchNVOSPreparationAndEnrollment(t *testing.T) {
	r := inventoryRequest(t)
	r.NVOSUsername = "nvosadmin"
	r.NVOSPassword = "nvos-password"
	source := `{"name":"switch rack","equipment":[{"label":"rack-z","type":"gb200-nvl72-rack","children":["switch-z"]},{"label":"switch-z","type":"gb200-nvl-switch-tray","container":"rack-z","protocols":[{"type":"Redfish","address":"0.0.0.0","port":25000}]}]}`
	if err := os.WriteFile(filepath.Join(r.Workspace, r.DatasetFile), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareInventory(r, false); err != nil {
		t.Fatal(err)
	}
	dataset, err := api.ReadDataset(r.Workspace, r.OutputDataset)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(dataset.Payload(), &doc); err != nil {
		t.Fatal(err)
	}
	var sw map[string]any
	for _, raw := range array(doc["equipment"]) {
		if obj(raw)["label"] == "switch-z" {
			sw = obj(raw)
		}
	}
	mac, ip := interfaceIdentity(sw, "nvos")
	if ip != "198.18.32.254" || mac == "" {
		t.Fatalf("NVOS address not allocated independently: %s", ip)
	}
	protocols := array(sw["protocols"])
	if len(protocols) != 2 {
		t.Fatal("actual NVOS runtime missing")
	}
	nv := obj(protocols[1])
	profile := obj(nv["profile_selection"])
	if profile["nvos_version"] != "25.02.2553" || profile["hardware_platform"] != "gb200-nvl-switch-tray" {
		t.Fatalf("GB200 requires the supported profile with successful no-diff apply semantics, got %v", profile)
	}
	if nv["management_mac"] != mac || nv["management_interface"] != "nvos" || nv["endpoint_mode"] != "port_map" || nv["nvue_port"] != float64(25001) {
		t.Fatal("NVOS runtime does not match declared identity/profile or collides with Redfish")
	}
	records, err := nico.ReadExpectedInventory(filepath.Join(r.Workspace, r.OutputInventory))
	if err != nil {
		t.Fatal(err)
	}
	var rec nico.ExpectedResourceSpec
	for _, v := range records {
		if v.Kind == nico.ExpectedSwitchResource {
			rec = v
		}
	}
	current := map[string]any{"bmcMacAddress": rec.ManagementMAC, "switchSerialNumber": rec.Desired["switchSerialNumber"], "metadata": map[string]any{"name": "switch-z"}, "nvosMacAddresses": []any{mac}, "nvosUsername": "nvosadmin", "nvosPassword": "nvos-password"}
	c := Client{RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
		if method == "GetAllExpectedSwitches" {
			return map[string]any{"expectedSwitches": []any{current}}, nil
		}
		return map[string]any{}, nil
	}}
	req := request()
	req.Workspace = r.Workspace
	req.DatasetFile = r.OutputDataset
	sim := stratumsim.Result{Name: "stratum", Namespace: "other-sim", DatasetSHA256: dataset.SHA256, EndpointMode: "pod-ports", Devices: []stratumsim.Device{{Label: "switch-z", Type: "gb200-nvl-switch-tray", BMC: &stratumsim.Endpoint{Ports: []stratumsim.Port{{TargetPort: 25000}}}, NVOS: &stratumsim.Endpoint{Ports: []stratumsim.Port{{Protocol: "NVUE", Port: 25001, TargetPort: 25001}, {Protocol: "SSH", Port: 25002, TargetPort: 25002}, {Protocol: "NMX-C", Port: 25003, TargetPort: 25003}}}}}}
	plan, err := c.makePlan(context.Background(), req, sim)
	if err != nil {
		t.Fatal(err)
	}
	current["nvosInterfaces"] = []any{map[string]any{"macAddress": mac, "isPrimary": true}}
	if _, err := c.makePlan(context.Background(), req, sim); err != nil {
		t.Fatalf("current NVOS interface response rejected: %v", err)
	}
	current["nvosInterfaces"] = []any{map[string]any{"macAddress": "02:00:00:00:ff:ff", "isPrimary": true}}
	if _, err := c.makePlan(context.Background(), req, sim); err == nil {
		t.Fatal("legacy MAC list concealed a conflicting current NVOS interface")
	}
	delete(current, "nvosInterfaces")
	routes := fleetRoutes(plan)
	if obj(obj(routes["routes"])[ip])["port"] != 25001 || obj(obj(routes["ssh_routes"])[ip])["port"] != 25002 || obj(obj(routes["nmxc_routes"])[ip])["port"] != 25003 {
		t.Fatal("NVOS transport maps are incomplete")
	}
	_, updates, err := c.enrollmentPlan(context.Background(), req, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].Current["nvosIpAddress"] != ip || updates[0].Current["nvosPassword"] != "nvos-password" {
		t.Fatal("native switch reconciliation lost address or credentials")
	}
	current["nvosIpAddress"] = "198.18.32.253"
	if _, _, err = c.enrollmentPlan(context.Background(), req, plan); err == nil {
		t.Fatal("accepted conflicting NVOS IP")
	}
	current["nvosIpAddress"] = nil
	sim.Devices[0].NVOS.Ports = sim.Devices[0].NVOS.Ports[:1]
	if _, err = c.makePlan(context.Background(), req, sim); err == nil {
		t.Fatal("accepted missing SSH/NMX-C")
	}
}

func TestFleetRoutesUseDeclaredParentHostPF(t *testing.T) {
	p := plan{Devices: []device{
		{Label: "host", Kind: "gb200-compute-tray", IP: "198.18.0.4", HostMAC: "02:00:00:00:00:04"},
		{Label: "dpu", Kind: "bluefield-dpu", Parent: "host", IP: "198.18.0.1", MAC: "02:00:00:00:00:01", HostMAC: "02:00:00:00:00:02"},
	}}
	ids := fleetRoutes(p)["identities"].(map[string]any)
	dpu := ids["198.18.0.1"].(map[string]any)
	if dpu["host_pf_mac"] != "02:00:00:00:00:04" || dpu["mac"] != "02:00:00:00:00:01" {
		t.Fatal("host PF confused with DPU boot or BMC identity", dpu)
	}
	if ids["198.18.0.4"].(map[string]any)["host_pf_mac"] != nil {
		t.Fatal("PF identity projected on host BMC")
	}
}
