// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"fmt"
	"net"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
)

type chassisFabric struct {
	CIDR, MAC, Switch string
}

// Read only the Devlab inventory extension. The Ethernet port and its MAC belong to
// the stock physical network model. The switch reference names another equipment row.
func equipmentFabric(rows []any, selected map[string]bool, reserved ...string) (map[string]chassisFabric, error) {
	declared := map[string]map[string]any{}
	macs := map[string]string{}
	for _, raw := range rows {
		row := obj(raw)
		name := str(row["label"])
		declared[name] = row
		if selected[name] {
			for _, nic := range array(row["management_interfaces"]) {
				if mac, err := net.ParseMAC(str(obj(nic)["mac"])); err == nil {
					macs[mac.String()] = name
				}
			}
		}
	}
	// ParseDataset already validated equipment references and containment cycles.
	rackOf := func(row map[string]any) string {
		for parent := str(row["container"]); parent != ""; parent = str(declared[parent]["container"]) {
			if declared[parent]["type"] == "gb200-nvl72-rack" {
				return parent
			}
		}
		return ""
	}
	result := map[string]chassisFabric{}
	addresses := map[string]string{}
	for name, row := range declared {
		ext, ok := obj(row["metadata"])["devlab"]
		if !selected[name] || !ok {
			continue
		}
		fields, ok := ext.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: metadata.devlab requires a mapping", name)
		}
		f := chassisFabric{}
		for k, v := range fields {
			if k == "firmware" {
				continue
			} // consumed by the native BMC initializer
			if !isCompute(str(row["type"])) {
				return nil, fmt.Errorf("%s: Devlab fabric settings require a compute tray", name)
			}
			value := str(v)
			if value == "" {
				return nil, fmt.Errorf("%s: empty or invalid Devlab %s", name, k)
			}
			switch k {
			case "connectx_ipv4":
				f.CIDR = value
			case "nvlink_switch":
				f.Switch = value
			default:
				return nil, fmt.Errorf("%s: unknown Devlab equipment field %s", name, k)
			}
		}
		if f.Switch != "" {
			sw := declared[f.Switch]
			if !selected[f.Switch] || row["type"] != "gb200-compute-tray" || sw["type"] != "gb200-nvl-switch-tray" || rackOf(row) == "" || rackOf(row) != rackOf(sw) {
				return nil, fmt.Errorf("%s: nvlink_switch %q must select a GB200 switch in the same rack", name, f.Switch)
			}
		}
		if f.CIDR != "" {
			for _, rawPort := range array(obj(row["physical_network"])["ports"]) {
				port := obj(rawPort)
				if port["name"] != "connectx0" {
					continue
				}
				source := obj(port["source"])
				mac, err := net.ParseMAC(str(source["mac"]))
				if source["type"] != "standalone" || (source["link_state"] != nil && source["link_state"] != "up") || err != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || f.MAC != "" {
					return nil, fmt.Errorf("%s: connectx0 requires one up standalone Ethernet port with a unicast MAC", name)
				}
				f.MAC = mac.String()
			}
			if f.MAC == "" {
				return nil, fmt.Errorf("%s: connectx_ipv4 requires a physical_network port named connectx0", name)
			}
			if owner := macs[f.MAC]; owner != "" {
				return nil, fmt.Errorf("%s: ConnectX MAC also used by %s", name, owner)
			}
			macs[f.MAC] = name
			addresses[name] = f.CIDR
		}
		result[name] = f
	}
	return result, devlab.ValidateConnectX(addresses, reserved...)
}
