// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	inventory "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"
)

// Project the already addressed rack without allocating or rewriting any identity.
func authoredInventory(r factorytypes.InventoryRequest, dataset *api.Dataset, selection []api.Equipment, equipment []any, selected map[string]bool, result factorytypes.InventoryResult, dry bool) (factorytypes.InventoryResult, error) {
	metadata := &inventory.Result{EndpointMode: "static", DatasetSHA256: dataset.SHA256, Planned: dry}
	byLabel := map[string]api.Equipment{}
	for _, item := range selection {
		byLabel[item.Label] = item
	}
	var records []nico.ExpectedResourceSpec
	for _, raw := range equipment {
		row := obj(raw)
		label := str(row["label"])
		item, ok := byLabel[label]
		if !ok || !item.Enabled {
			delete(selected, label)
			continue
		}
		rack := item.Container
		for rack != "" && !strings.HasSuffix(byLabel[rack].Type, "-rack") && byLabel[rack].Type != "rack" {
			rack = byLabel[rack].Container
		}
		if strings.HasSuffix(item.Type, "-rack") {
			records = append(records, nico.ExpectedResourceSpec{Kind: nico.ExpectedRackResource, RackID: label, Desired: map[string]any{"name": label, "rackProfileId": r.RackProfileID}})
			continue
		}
		d := inventory.Device{Label: label, Type: item.Type, Rack: rack}
		var kind nico.ExpectedResourceKind
		var serialKey string
		switch item.Type {
		case "bluefield-dpu", "gb200-compute-tray", "vera-rubin-compute-tray":
			kind, serialKey = nico.ExpectedMachineResource, "chassisSerialNumber"
		case "gb200-nvl-switch-tray", "vera-rubin-nvl-switch-tray":
			kind, serialKey = nico.ExpectedSwitchResource, "switchSerialNumber"
		case "gb200-power-shelf-33kw", "vera-rubin-power-shelf-110kw":
			kind, serialKey = nico.ExpectedPowerShelfResource, "shelfSerialNumber"
		default:
			continue
		}
		for _, p := range item.Protocols {
			switch strings.ToLower(p.Type) {
			case "redfish":
				d.BMC = &inventory.Endpoint{Ports: []inventory.Port{{Protocol: "redfish", Port: 443, TargetPort: p.Port}}}
			case "nvos":
				d.NVOS = &inventory.Endpoint{Ports: []inventory.Port{{Protocol: "nvue", Port: 443, TargetPort: p.NVUEPort}, {Protocol: "ssh", Port: 22, TargetPort: p.SSHPort}, {Protocol: "nmxc", Port: 9370, TargetPort: p.NMXCPort}}}
			}
		}
		mac, address := interfaceIdentity(row, "bmc")
		serial := equipmentSerial(row)
		if _, err := net.ParseMAC(mac); err != nil || net.ParseIP(address) == nil || rack == "" || serial == "" || d.BMC == nil {
			return result, fmt.Errorf("incomplete authored BMC or rack identity for %s", label)
		}
		metadata.Devices = append(metadata.Devices, d)
		if item.Type == "bluefield-dpu" {
			continue
		}
		desired := map[string]any{"name": label, serialKey: serial, "rackId": rack}
		creds := &nico.ExpectedResourceCredentials{DefaultBMCUsername: r.BMCUsername, DefaultBMCPassword: r.BMCPassword}
		if kind == nico.ExpectedSwitchResource {
			nvos, ip := interfaceIdentity(row, "nvos")
			if _, err := net.ParseMAC(nvos); err != nil || net.ParseIP(ip) == nil || d.NVOS == nil || r.NVOSUsername == "" || r.NVOSPassword == "" {
				return result, fmt.Errorf("missing authored NVOS identity or credentials for %s", label)
			}
			desired["nvosMacAddresses"] = []string{nvos}
			creds.NvOSUsername, creds.NvOSPassword = r.NVOSUsername, r.NVOSPassword
		}
		records = append(records, nico.ExpectedResourceSpec{Kind: kind, ManagementMAC: mac, Desired: desired, CreateCredentials: creds})
	}
	if len(metadata.Devices) == 0 {
		return result, fmt.Errorf("static equipment has no selected native devices")
	}
	if err := attachExpectedDPUs(equipment, selected, records, r.RESTInterfaceDeclarations != nil && *r.RESTInterfaceDeclarations); err != nil {
		return result, err
	}
	result.Equipment, result.Records = metadata, len(records)
	if dry {
		// Downstream rack checks can read the original authored document during planning.
		result.DatasetFile = r.DatasetFile
		for _, record := range records {
			result.PlannedRecords = append(result.PlannedRecords, factorytypes.PlannedRackMember{Kind: string(record.Kind), RackID: record.RackID, Desired: record.Desired})
		}
	} else {
		source, err := api.ReadDatasetFile(r.Workspace, r.DatasetFile)
		if err != nil {
			return result, err
		}
		verified, err := api.ParseDataset(source)
		if err != nil || verified.SHA256 != dataset.SHA256 {
			return result, fmt.Errorf("equipment changed during preparation")
		}
		if err = privateOutput(r.Workspace, r.OutputDataset, source); err != nil {
			return result, err
		}
		data, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			return result, err
		}
		if err = privateOutput(r.Workspace, r.OutputInventory, data); err != nil {
			return result, err
		}
	}
	return result, nil
}
