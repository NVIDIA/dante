// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"reflect"
	"strings"
)

func isCompute(kind string) bool {
	return kind == "vera-rubin-compute-tray" || kind == "gb200-compute-tray"
}

// Older REST deployments do not carry Expected Machine interfaces. Project
// the prepared physical declarations through Core, preserving matching native
// declarations and refusing to replace an interface owned by another source.
func preparedDPUNICs(host device, devices []device, existing []any) ([]any, error) {
	wanted := []any{}
	for _, d := range devices {
		if d.Parent != host.Label {
			continue
		}
		for _, n := range []struct {
			mac, ip, role, segment string
		}{
			{d.MAC, d.IP, "EXPECTED_INTERFACE_ROLE_DPU_BMC", "UNDERLAY"},
			{d.HostMAC, d.HostIP, "EXPECTED_INTERFACE_ROLE_DPU_OS", "UNDERLAY"},
		} {
			if n.mac == "" || n.ip == "" {
				return nil, fmt.Errorf("attached DPU has incomplete prepared interfaces: %s", d.Label)
			}
			wanted = append(wanted, map[string]any{"macAddress": n.mac, "fixedIp": n.ip, "role": n.role, "networkSegmentType": n.segment, "ipAllocation": "EXPECTED_INTERFACE_IP_ALLOCATION_FIXED"})
		}
	}
	if len(existing) == 0 {
		return wanted, nil
	}
	if len(existing) != len(wanted) {
		return nil, fmt.Errorf("attached DPU interface count conflicts: %s", host.Label)
	}
	used := map[int]bool{}
	for _, raw := range wanted {
		n := obj(raw)
		found := false
		for i, v := range existing {
			old := obj(v)
			if used[i] || !strings.EqualFold(str(old["macAddress"]), str(n["macAddress"])) {
				continue
			}
			for k, w := range n {
				value := old[k]
				if k == "macAddress" {
					value = strings.ToLower(str(value))
				}
				if k == "primary" && value == nil {
					value = false
				}
				if !reflect.DeepEqual(value, w) {
					return nil, fmt.Errorf("attached DPU interface conflicts: %s", host.Label)
				}
			}
			used[i] = true
			found = true
			break
		}
		if !found {
			return nil, fmt.Errorf("attached DPU MAC conflicts: %s", host.Label)
		}
	}
	return existing, nil
}

func interfaceIdentity(e map[string]any, kind string) (mac, ip string) {
	for _, raw := range array(e["management_interfaces"]) {
		i := obj(raw)
		if i["kind"] == kind {
			assignment := obj(i["assignment"])
			address := str(assignment["address"])
			if assignment["type"] == "dhcp" {
				address = str(assignment["requested_address"])
			}
			return str(i["mac"]), address
		}
	}
	return "", ""
}

func equipmentSerial(e map[string]any) string {
	for _, raw := range array(e["hardware_identity"]) {
		i := obj(raw)
		if i["kind"] == "system" {
			return str(i["serial_number"])
		}
	}
	// Chassis-only power shelves have no ComputerSystem identity.
	for _, raw := range array(e["hardware_identity"]) {
		i := obj(raw)
		if i["kind"] == "chassis" {
			return str(i["serial_number"])
		}
	}
	return ""
}

// Each DPU belongs to one expected host; it is never imported as another host.
func attachExpectedDPUs(equipment []any, selected map[string]bool, records []nico.ExpectedResourceSpec, restInterfaces bool) error {
	byLabel := map[string]map[string]any{}
	used := map[string]bool{}
	for _, raw := range equipment {
		e := obj(raw)
		if selected[str(e["label"])] {
			byLabel[str(e["label"])] = e
		}
	}
	for _, record := range records {
		if record.Kind != nico.ExpectedMachineResource {
			continue
		}
		host := byLabel[str(record.Desired["name"])]
		serials, nics := []any{}, []any{}
		for _, raw := range array(host["attachments"]) {
			a := obj(raw)
			label := str(a["equipment"])
			dpu := byLabel[label]
			if a["kind"] != "pcie_card" || dpu["type"] != "bluefield-dpu" || used[label] {
				return fmt.Errorf("host %s requires unique selected BlueField attachments", host["label"])
			}
			used[label] = true
			serials = append(serials, equipmentSerial(dpu))
			for _, role := range []struct{ kind, role, segment string }{{"bmc", "DpuBmc", "Underlay"}, {"boot", "DpuOs", "Underlay"}} {
				mac, ip := interfaceIdentity(dpu, role.kind)
				if role.kind == "boot" {
					var err error
					mac, ip, err = sourceIdentity(dpu, byLabel)
					if err != nil {
						return err
					}
				}
				if mac == "" || ip == "" {
					return fmt.Errorf("DPU %s requires prepared BMC and OS interfaces", label)
				}
				nics = append(nics, map[string]any{"macAddress": mac, "fixedIp": ip, "role": role.role, "networkSegmentType": role.segment, "ipAllocation": "Fixed"})
			}
		}
		if len(serials) > 0 {
			mac, ip, err := sourceIdentity(host, byLabel)
			if err != nil {
				return err
			}
			nics = append(nics, map[string]any{"macAddress": mac, "fixedIp": ip, "primary": true, "role": "Host", "networkSegmentType": "Admin", "ipAllocation": "Fixed"})
			record.Desired["fallbackDPUSerialNumbers"] = serials
			if restInterfaces {
				record.Desired["interfaces"] = nics
			}
			record.Desired["isDpfEnabled"] = true
		}
	}
	for label, e := range byLabel {
		if e["type"] == "bluefield-dpu" && !used[label] {
			return fmt.Errorf("DPU %s is not attached to a selected host", label)
		}
	}
	return nil
}
