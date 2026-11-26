// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
)

// ModelStratumSIMDataset supplies a reproducible lab identity plan without
// modifying the source document, StratumSIM, networking, or NICo. A modeled
// identity must be served by the adapter before it can be registered in NICo.
func ModelStratumSIMDataset(manifest StratumSIMDataset, hardware []StratumSIMDatasetHardware) (*dataset.Model, error) {
	model := &dataset.Model{Version: "dante-tray-host-v1", Devices: []dataset.Device{}, Assumptions: []string{
		"One enabled compute tray is modeled as one NICo host; this is a lab projection, not a claim about physical server boundaries.",
		"DANTE supplies unique locally administered BMC and host MACs, a stable UUID when absent, and a NICo-compatible serial alias; original Redfish system identity is retained.",
		"Virtual BMC addresses encode the source YAML Redfish port in 198.19.0.0/16; routing uses separately observed runtime ports. Neither is an acquired DHCP lease or host interface address.",
		"Physical rack membership follows container links, not power-feed parents. Switches and power shelves remain separate device classes; cooling and electrical infrastructure remain simulator inventory.",
		"No DPU, RAM capacity, CPU count, GPU count, physical boot, or hardware attestation is inferred from an equipment count.",
	}}
	byLabel := map[string]StratumSIMDatasetEquipment{}
	for _, item := range manifest.Equipment {
		byLabel[item.Label] = item
	}
	seen := map[string]string{}
	claim := func(kind, value, label string) error {
		key := kind + ":" + strings.ToLower(value)
		if prior := seen[key]; prior != "" {
			return fmt.Errorf("dataset modeled %s collision between %s and %s; no identity was registered", kind, prior, label)
		}
		seen[key] = label
		return nil
	}
	for _, observed := range hardware {
		item, ok := byLabel[observed.Label]
		if !ok || observed.Type != item.Type || !item.Enabled {
			return nil, fmt.Errorf("dataset hardware %q does not match enabled source equipment", observed.Label)
		}
		if observed.Error != "" {
			return nil, fmt.Errorf("dataset hardware %s could not be observed: %s", item.Label, observed.Error)
		}
		role := "inventory"
		switch {
		case strings.Contains(item.Type, "compute"), item.Type == "dgx-h100":
			role = "host"
		case strings.Contains(item.Type, "switch"):
			role = "switch"
		case strings.Contains(item.Type, "power-shelf"):
			role = "power_shelf"
		}
		rack := ""
		visited := map[string]bool{}
		for container := item.Container; container != ""; container = byLabel[container].Container {
			if visited[container] {
				return nil, fmt.Errorf("dataset physical containment cycle at %s", container)
			}
			visited[container] = true
			parent, exists := byLabel[container]
			if !exists {
				return nil, fmt.Errorf("dataset missing physical container %s", container)
			}
			if parent.Type == "rack" || strings.HasSuffix(parent.Type, "-rack") {
				rack = parent.Label
				break
			}
		}
		if observed.RedfishPort < 1 || observed.RedfishPort > 65535 || observed.RedfishAddress != "0.0.0.0" {
			return nil, fmt.Errorf("dataset equipment %s requires an observed IPv4 wildcard Redfish listener for in-cluster routing", item.Label)
		}
		device := dataset.Device{Label: item.Label, Type: item.Type, Role: role, Rack: rack, RedfishPort: observed.RedfishPort}
		for _, protocol := range item.Protocols {
			if protocol.Type == "Redfish" {
				if device.SourceRedfishPort != 0 {
					return nil, fmt.Errorf("dataset equipment %s has ambiguous Redfish listeners", item.Label)
				}
				device.SourceRedfishPort = protocol.Port
			}
		}
		if device.SourceRedfishPort == 0 {
			return nil, fmt.Errorf("dataset equipment %s has no Redfish listener", item.Label)
		}
		identity := model.Version + ":" + item.Label
		mac := func(kind string) string {
			hash := sha256.Sum256([]byte(identity + ":" + kind))
			return fmt.Sprintf("02:%02x:%02x:%02x:%02x:%02x", hash[0], hash[1], hash[2], hash[3], hash[4])
		}
		device.BMCMAC = mac("bmc")
		// The loader requires distinct listener ports. Encoding that port avoids
		// hash collisions at thousands of devices and never depends on rack
		// selection or equipment ordering. The /16 broadcast is not usable.
		if device.SourceRedfishPort >= 65535 || device.SourceRedfishPort < 1 {
			return nil, fmt.Errorf("dataset Redfish port for %s cannot map to a usable virtual BMC address", item.Label)
		}
		device.BMCAddress = fmt.Sprintf("198.19.%d.%d", device.SourceRedfishPort/256, device.SourceRedfishPort%256)
		device.ExpectedSerial = nicoExpectedMachineSerial("STRATUMSIM-" + item.Label)
		if role == "host" {
			if len(observed.Systems) != 1 || observed.Systems[0].Serial == "" {
				return nil, fmt.Errorf("compute tray %s requires exactly one identified source system for the one-tray host model", item.Label)
			}
			device.SourceSystem = observed.Systems[0]
			device.ExpectedSerial = nicoExpectedMachineSerial(device.SourceSystem.Serial)
			device.SystemUUID = device.SourceSystem.UUID
			if device.SystemUUID == "" {
				device.SystemUUID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(identity)).String()
			} else if parsed, err := uuid.Parse(device.SystemUUID); err != nil || parsed == uuid.Nil {
				return nil, fmt.Errorf("compute tray %s has an invalid source UUID", item.Label)
			}
			device.HostMAC = mac("host")
			if err := claim("uuid", device.SystemUUID, item.Label); err != nil {
				return nil, err
			}
			if err := claim("mac", device.HostMAC, item.Label); err != nil {
				return nil, err
			}
		}
		for kind, value := range map[string]string{"mac": device.BMCMAC, "address": device.BMCAddress, "serial": device.ExpectedSerial, "label": device.Label, "runtime_port": fmt.Sprint(device.RedfishPort)} {
			if err := claim(kind, value, item.Label); err != nil {
				return nil, err
			}
		}
		model.Devices = append(model.Devices, device)
	}
	sort.Slice(model.Devices, func(i, j int) bool { return model.Devices[i].Label < model.Devices[j].Label })
	return model, nil
}
