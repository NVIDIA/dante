// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"gopkg.in/yaml.v3"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
)

func TestNVL72WorkshopInventoryAndEnrollment(t *testing.T) {
	t.Run("REST identity only", func(t *testing.T) { testWorkshopProfile(t, false) })
	t.Run("REST interface declarations", func(t *testing.T) { testWorkshopProfile(t, true) })
}

func testWorkshopProfile(t *testing.T, restInterfaces bool) {
	workspace := t.TempDir()
	dataset, err := os.ReadFile("../../../../../devlab/racks/nvl72/equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "equipment.yaml"), dataset, 0600); err != nil {
		t.Fatal(err)
	}
	authored := true
	r := factorytypes.InventoryRequest{Authored: &authored, AdminNetwork: "192.168.50.0/24", DPUOSNetwork: "198.20.0.0/20", Workspace: workspace, DatasetFile: "equipment.yaml", OutputDataset: "prepared.yaml", OutputInventory: "expected.json", Racks: []string{"nvl72-r01"}, BMCNetwork: "198.18.0.0/20", HostNetwork: "198.19.0.0/20", BMCUsername: "test-user", BMCPassword: "test-only", RackProfileID: "DEVLAB_NVL72_NVIDIA"}
	r.RESTInterfaceDeclarations = &restInterfaces
	r.NVOSUsername, r.NVOSPassword = "admin", "test-only"
	result, err := PrepareInventory(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Records != 36 {
		t.Fatalf("expected rack plus 35 devices, got %d", result.Records)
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
			if record.Desired["isDpfEnabled"] != true || len(array(record.Desired["fallbackDPUSerialNumbers"])) != 2 {
				t.Fatalf("host missing managed DPU declaration: %v", record.Desired)
			}
			for _, value := range array(record.Desired["fallbackDPUSerialNumbers"]) {
				serial := str(value)
				if serial == "" || serials[serial] {
					t.Fatal("missing or shared DPU serial")
				}
				serials[serial] = true
			}
			roles := map[string]int{}
			for _, raw := range array(record.Desired["interfaces"]) {
				roles[str(obj(raw)["role"])]++
			}
			for role, count := range map[string]int{"Host": 1, "DpuOs": 2, "DpuBmc": 2} {
				if restInterfaces && roles[role] != count {
					t.Fatalf("missing paired %s interface", role)
				}
			}
			if !restInterfaces && record.Desired["interfaces"] != nil {
				t.Fatal("unsupported interface fields leaked to legacy REST")
			}
		}
		if record.Kind == nico.ExpectedRackResource && record.Desired["rackProfileId"] != "DEVLAB_NVL72_NVIDIA" {
			t.Fatal("expected NVL72 rack profile")
		}
	}
	if counts[nico.ExpectedMachineResource] != 18 || counts[nico.ExpectedSwitchResource] != 9 || counts[nico.ExpectedPowerShelfResource] != 8 {
		t.Fatalf("wrong workshop topology: %v", counts)
	}
	prepared, _ := os.ReadFile(filepath.Join(workspace, "prepared.yaml"))
	var doc map[string]any
	if err := yaml.Unmarshal(prepared, &doc); err != nil {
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
	if dpus != 36 {
		t.Fatalf("expected 36 DPUs, got %d", dpus)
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
	sim := *result.Equipment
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
	fleetRequest.InitializeFromEquipment = &authored
	fleetRequest.AdminNetwork = r.AdminNetwork
	fleetRequest.BMCNetwork = r.BMCNetwork
	fleetRequest.Workspace, fleetRequest.DatasetFile, fleetRequest.HostNetwork = workspace, "prepared.yaml", r.HostNetwork
	plan, err := client.makePlan(context.Background(), fleetRequest, sim)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Devices) != 71 {
		t.Fatalf("expected 71 BMC endpoints, got %d", len(plan.Devices))
	}
	pairs, err := chassisPairs(plan)
	if err != nil {
		t.Fatal(err)
	}
	workers := map[string]bool{}
	perHost := map[string]int{}
	for _, pair := range pairs {
		if pair.DPUEquipment == "" || pair.Worker == "" || workers[pair.Worker] {
			t.Fatalf("invalid DPU identity: %v", pair)
		}
		workers[pair.Worker] = true
		perHost[pair.Name]++
	}
	if len(workers) != 36 || len(perHost) != 18 {
		t.Fatal("incomplete NVL72 chassis inventory")
	}
	for host, count := range perHost {
		if count != 2 {
			t.Fatalf("%s has %d DPUs", host, count)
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
		if isCompute(d.Kind) && (!strings.HasPrefix(d.HostIP, "192.168.50.") || sourceSegment(d, plan.Devices) != "ADMIN") {
			t.Fatalf("DPU-backed host transport: %+v", d)
		}
	}
	for _, update := range updates {
		if isCompute(update.Kind) && (update.Current["dpuMode"] != "DPU_MODE" || len(array(update.Current["hostNics"])) != 5) {
			t.Fatal("enrollment dropped DPU interfaces or policy")
		}
	}
	config := coreTOML(factorytypes.SiteRequest{SiteName: "workshop", Name: "workshop-core", HostNetwork: r.HostNetwork, BMCNetwork: r.BMCNetwork, RMSAddress: "http://rms", AdminNetwork: r.AdminNetwork, RackProfileID: "DEVLAB_NVL72_NVIDIA", RackProductFamily: "gb200", RackHardwareTopology: "gb200_nvl72r1_c2g4_topology", RackComputeCount: 18, RackSwitchCount: 9, RackPowerShelfCount: 8})
	for _, check := range []string{`[rack_profiles."DEVLAB_NVL72_NVIDIA"]`, "count = 18", "count = 9", "count = 8", "[pools.fnn-asn]", "[networks.admin]", `prefix = "192.168.50.0/24"`} {
		if !strings.Contains(config, check) {
			t.Fatalf("missing gate %s", check)
		}
	}
}
