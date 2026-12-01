// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

func TestWorkshopProfileMatchesFiveDevicesAndReducedNICoGates(t *testing.T) {
	t.Run("REST identity only", func(t *testing.T) { testWorkshopProfile(t, false) })
	t.Run("REST interface declarations", func(t *testing.T) { testWorkshopProfile(t, true) })
}

func testWorkshopProfile(t *testing.T, restInterfaces bool) {
	workspace := t.TempDir()
	dataset, err := os.ReadFile("../../../../../docs/examples/dsx/nico-simulator-factory/workshop-equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "equipment.yaml"), dataset, 0600); err != nil {
		t.Fatal(err)
	}
	r := factorytypes.InventoryRequest{Workspace: workspace, DatasetFile: "equipment.yaml", OutputDataset: "prepared.yaml", OutputInventory: "expected.json", Racks: []string{"workshop-rack-1"}, BMCNetwork: "198.18.32.0/24", HostNetwork: "198.19.32.0/24", BMCUsername: "test-user", BMCPassword: "test-only", RackProfileID: "WORKSHOP_3_1_1"}
	r.RESTInterfaceDeclarations = &restInterfaces
	r.NVOSUsername, r.NVOSPassword = "admin", "test-only"
	result, err := PrepareInventory(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Records != 6 {
		t.Fatalf("expected rack plus five devices, got %d", result.Records)
	}
	data, _ := os.ReadFile(filepath.Join(workspace, "expected.json"))
	var records []nico.ExpectedResourceSpec
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	counts := map[nico.ExpectedResourceKind]int{}
	serials := map[string]bool{}
	for _, record := range records {
		counts[record.Kind]++
		if record.Kind == nico.ExpectedMachineResource {
			if record.Desired["isDpfEnabled"] != true || len(array(record.Desired["fallbackDPUSerialNumbers"])) != 1 {
				t.Fatalf("host missing managed DPU declaration: %v", record.Desired)
			}
			serial := str(array(record.Desired["fallbackDPUSerialNumbers"])[0])
			if serial == "" || serials[serial] {
				t.Fatal("missing or shared DPU serial")
			}
			serials[serial] = true
			roles := map[string]int{}
			for _, raw := range array(record.Desired["interfaces"]) {
				roles[str(obj(raw)["role"])]++
			}
			for _, role := range []string{"Host", "DpuOs", "DpuBmc"} {
				if restInterfaces && roles[role] != 1 {
					t.Fatalf("missing unique %s interface", role)
				}
			}
			if !restInterfaces && record.Desired["interfaces"] != nil {
				t.Fatal("unsupported interface fields leaked to legacy REST")
			}
		}
		if record.Kind == nico.ExpectedRackResource && record.Desired["rackProfileId"] != "WORKSHOP_3_1_1" {
			t.Fatal("full rack profile leaked into workshop inventory")
		}
	}
	if counts[nico.ExpectedMachineResource] != 3 || counts[nico.ExpectedSwitchResource] != 1 || counts[nico.ExpectedPowerShelfResource] != 1 {
		t.Fatalf("wrong workshop topology: %v", counts)
	}
	prepared, _ := os.ReadFile(filepath.Join(workspace, "prepared.yaml"))
	var doc map[string]any
	if err := json.Unmarshal(prepared, &doc); err != nil {
		t.Fatal(err)
	}
	dpus := 0
	for _, raw := range array(doc["equipment"]) {
		equipment := obj(raw)
		for _, protocol := range array(equipment["protocols"]) {
			if obj(protocol)["type"] == "Redfish" && obj(protocol)["serial_number"] != nil {
				t.Fatal("retired Redfish serial field emitted")
			}
		}
		if equipment["type"] == "bluefield-dpu" {
			dmi := obj(equipment["dmi"])
			if dmi["board_name"] != "BlueField SoC" || dmi["product_name"] != "BlueField-3 SmartNIC Main Card" || dmi["system_vendor"] != "NVIDIA" {
				t.Fatal("workshop DPU requires a complete native DMI identity", dmi)
			}
			if dmi["product_serial"] != equipmentSerial(equipment) {
				t.Fatal("workshop DMI serial must match its resolved hardware identity", dmi)
			}
			dpus++
			if !serials[equipmentSerial(equipment)] {
				t.Fatal("DPU serial differs from expected attachment")
			}
			bmc, bmcIP := interfaceIdentity(equipment, "bmc")
			osMAC, osIP := interfaceIdentity(equipment, "boot")
			if bmc == osMAC || bmcIP == osIP || bmcIP == "" || osIP == "" {
				t.Fatal("DPU BMC and OS must have distinct identities")
			}
		}
	}
	if dpus != 3 {
		t.Fatalf("expected three DPUs, got %d", dpus)
	}
	networks := map[string]netip.Prefix{}
	for _, raw := range array(doc["management_networks"]) {
		n := obj(raw)
		prefix, err := netip.ParsePrefix(str(n["cidr"]))
		if err != nil {
			t.Fatal(err)
		}
		networks[str(n["label"])] = prefix
	}
	for _, raw := range array(doc["equipment"]) {
		for _, rawNIC := range array(obj(raw)["management_interfaces"]) {
			nic := obj(rawNIC)
			address := str(obj(nic["assignment"])["address"])
			if address == "" {
				continue
			}
			ip, err := netip.ParseAddr(address)
			if err != nil || !networks[str(nic["network"])].Contains(ip) {
				t.Fatalf("source address does not belong to its authored management network: %v", nic)
			}
		}
	}
	datasetModel, err := api.ReadDataset(workspace, "prepared.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sim := stratumsim.Result{Namespace: "other-sim", Name: "stratum", EndpointMode: "pod-ports", DatasetSHA256: datasetModel.SHA256}
	for _, raw := range array(doc["equipment"]) {
		e := obj(raw)
		device := stratumsim.Device{Label: str(e["label"]), Type: str(e["type"]), Rack: str(e["container"])}
		for _, rawProtocol := range array(e["protocols"]) {
			protocol := obj(rawProtocol)
			if protocol["type"] == "Redfish" {
				device.BMC = &stratumsim.Endpoint{Ports: []stratumsim.Port{{TargetPort: int(protocol["port"].(float64))}}}
			}
			if protocol["type"] == "NVOS" {
				device.NVOS = &stratumsim.Endpoint{Ports: []stratumsim.Port{
					{Protocol: "NVUE", Port: 443, TargetPort: int(protocol["nvue_port"].(float64))},
					{Protocol: "SSH", Port: 22, TargetPort: int(protocol["ssh_port"].(float64))},
					{Protocol: "NMX-C", Port: 9370, TargetPort: int(protocol["nmxc_port"].(float64))},
				}}
			}
		}
		if device.BMC != nil {
			sim.Devices = append(sim.Devices, device)
		}
	}
	client := Client{RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
		out := map[string]any{}
		for _, record := range records {
			collection, query, serial := "", "", ""
			switch record.Kind {
			case nico.ExpectedMachineResource:
				collection, query, serial = "expectedMachines", "GetAllExpectedMachines", "chassisSerialNumber"
			case nico.ExpectedSwitchResource:
				collection, query, serial = "expectedSwitches", "GetAllExpectedSwitches", "switchSerialNumber"
			case nico.ExpectedPowerShelfResource:
				collection, query, serial = "expectedPowerShelves", "GetAllExpectedPowerShelves", "shelfSerialNumber"
			}
			if query == method {
				m := map[string]any{"bmcMacAddress": record.ManagementMAC, "metadata": map[string]any{"name": record.Desired["name"]}, serial: record.Desired[serial]}
				for _, key := range []string{"fallbackDPUSerialNumbers", "nvosMacAddresses"} {
					if value, ok := record.Desired[key]; ok {
						m[key] = value
					}
				}
				for _, rawNIC := range array(record.Desired["interfaces"]) {
					nic := obj(rawNIC)
					role := map[string]string{"Host": "HOST", "DpuOs": "DPU_OS", "DpuBmc": "DPU_BMC"}[str(nic["role"])]
					segment := map[string]string{"Underlay": "UNDERLAY", "HostInband": "HOST_INBAND", "Admin": "ADMIN"}[str(nic["networkSegmentType"])]
					m["hostNics"] = append(array(m["hostNics"]), map[string]any{"macAddress": nic["macAddress"], "fixedIp": nic["fixedIp"], "primary": nic["primary"], "role": "EXPECTED_INTERFACE_ROLE_" + role, "networkSegmentType": segment, "ipAllocation": "EXPECTED_INTERFACE_IP_ALLOCATION_FIXED"})
				}
				out[collection] = append(array(out[collection]), m)
			}
		}
		return out, nil
	}}
	fleetRequest := request()
	fleetRequest.Workspace, fleetRequest.DatasetFile, fleetRequest.HostNetwork = workspace, "prepared.yaml", r.HostNetwork
	plan, err := client.makePlan(context.Background(), fleetRequest, sim)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Devices) != 8 {
		t.Fatalf("expected eight BMC endpoints, got %d", len(plan.Devices))
	}
	pairs, err := chassisPairs(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range pairs {
		host := pair.Name
		expected := map[string]string{"workshop-host-1": "198.19.64.11/24", "workshop-host-2": "198.19.64.12/24", "workshop-host-3": "198.19.64.13/24"}
		if len(pairs) != 3 || pair.ConnectX != expected[host] || pair.ConnectXMAC == "" || pair.NVLink == nil || pair.NVLink.Switch != "workshop-nvlink-switch-1" || pair.NVLink.BMC == pair.NVLink.NVOS {
			t.Fatalf("prepared chassis: %+v", pair)
		}
	}
	_, updates, err := client.enrollmentPlan(context.Background(), fleetRequest, plan)
	if err != nil {
		t.Fatal(err)
	}
	direct := fleetRequest
	direct.RedfishProviders = map[string]string{"host-bmc": "rust"}
	for _, d := range plan.Devices {
		if isCompute(d.Kind) {
			d.Current["bmcRetainCredentials"] = true
		}
	}
	_, nativeUpdates, err := client.enrollmentPlan(context.Background(), direct, plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range nativeUpdates {
		if d.Current["bmcRetainCredentials"] != !isCompute(d.Kind) {
			t.Fatalf("incorrect credential retention for %s", d.Label)
		}
	}
	for _, d := range plan.Devices {
		if d.Kind == "bluefield-dpu" && (!strings.HasPrefix(d.HostIP, "198.20.") || sourceSegment(d, plan.Devices) != "UNDERLAY") {
			t.Fatalf("DPU OS transport: %+v", d)
		}
		if isCompute(d.Kind) && (!strings.HasPrefix(d.HostIP, "10.224.") || sourceSegment(d, plan.Devices) != "ADMIN") {
			t.Fatalf("DPU-backed host transport: %+v", d)
		}
	}
	for _, update := range updates {
		if isCompute(update.Kind) && (update.Current["dpuMode"] != "DPU_MODE" || len(array(update.Current["hostNics"])) != 3) {
			t.Fatal("enrollment dropped DPU interfaces or policy")
		}
	}
	config := coreTOML(factorytypes.SiteRequest{SiteName: "workshop", Name: "workshop-core", HostNetwork: r.HostNetwork, BMCNetwork: r.BMCNetwork, RMSAddress: "http://rms", RackProfileID: "WORKSHOP_3_1_1", RackProductFamily: "gb200", RackHardwareTopology: "gb200_nvl72r1_c2g4_topology", RackComputeCount: 3, RackSwitchCount: 1, RackPowerShelfCount: 1})
	for _, check := range []string{`[rack_profiles."WORKSHOP_3_1_1"]`, "count = 3", "count = 1", "[pools.fnn-asn]", "[networks.admin]", `prefix = "10.224.0.0/20"`} {
		if !strings.Contains(config, check) {
			t.Fatalf("missing gate %s", check)
		}
	}
	if strings.Contains(config, "count = 18") || strings.Contains(config, "count = 9") || strings.Contains(config, "count = 8") {
		t.Fatal("workshop still requires a full rack")
	}
}
