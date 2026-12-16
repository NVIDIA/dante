// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

func rackTopologySerial(rack string) string {
	if rack == "" {
		return ""
	}
	digest := sha256.Sum256([]byte("devlab-rack:" + rack))
	value := binary.BigEndian.Uint64(digest[:8]) & 0x7fffffffffffffff
	if value == 0 {
		value = 1
	}
	return strconv.FormatUint(value, 10)
}

func chassisPairs(p plan) ([]types.Chassis, error) {
	racks := map[string]string{}
	for _, endpoint := range p.Simulator.Devices {
		racks[endpoint.Label] = endpoint.Rack
	}
	switches := map[string][]device{}
	hosts := map[string]device{}
	positions := map[string]uint8{}
	hostCounts := map[string]uint8{}
	for _, d := range p.Devices {
		if rack := racks[d.Label]; rack != "" && d.Kind == "gb200-nvl-switch-tray" {
			switches[rack] = append(switches[rack], d)
		}
		if isCompute(d.Kind) {
			hosts[d.Label] = d
			if rack := racks[d.Label]; rack != "" && d.Kind == "gb200-compute-tray" {
				index := hostCounts[rack]
				if index >= 18 {
					return nil, fmt.Errorf("%s: NVL72 rack exceeds eighteen compute trays", rack)
				}
				position := index + 11
				if index >= 8 {
					position += 9
				}
				positions[d.Label] = position
				hostCounts[rack]++
			}
		}
	}
	attached := map[string]bool{}
	var pairs []types.Chassis
	for _, d := range p.Devices {
		if d.Kind != "bluefield-dpu" {
			continue
		}
		h, ok := hosts[d.Parent]
		if !ok {
			return nil, fmt.Errorf("missing compute host for DPU %s", d.Label)
		}
		attached[d.Parent] = true
		worker := strings.ReplaceAll("node-"+h.MAC+"-device-"+d.MAC, ":", "-")
		pair := types.Chassis{DPUEquipment: d.Label, Name: h.Label, HostPFMAC: h.HostMAC, Worker: worker, Host: types.BMC{Serial: h.Serial, Address: h.IP, Port: h.Port}, DPU: types.BMC{Serial: d.Serial, Address: d.IP, Port: d.Port}}
		if position, ok := positions[h.Label]; ok {
			pair.RackPosition = &position
			pair.RackSerial = rackTopologySerial(racks[h.Label])
		}
		rack := racks[h.Label]
		fabric, authored := p.Fabric[h.Label]
		pair.ConnectX, pair.ConnectXMAC = fabric.CIDR, fabric.MAC
		for _, sw := range switches[rack] {
			if h.Kind != "gb200-compute-tray" || (authored && fabric.Switch != sw.Label) || (!authored && len(switches[rack]) != 1) {
				continue
			}
			pair.NVLink = &types.NVLinkPeer{Rack: rack, Switch: sw.Label, BMC: sw.IP, NVOS: sw.NVOSIP}
		}
		if fabric.Switch != "" && pair.NVLink == nil {
			return nil, fmt.Errorf("%s: NVLink switch %s missing from observed rack %s", h.Label, fabric.Switch, rack)
		}
		pairs = append(pairs, pair)
	}
	if len(hosts) != len(attached) {
		return nil, fmt.Errorf("chassis requires a DPU attachment per compute host")
	}
	return pairs, nil
}

func rackDevices(p plan) []types.RackDevice {
	racks := make(map[string]string)
	for _, ep := range p.Simulator.Devices {
		racks[ep.Label] = ep.Rack
	}
	var devices []types.RackDevice
	switchIndices := map[string]uint32{}
	for _, d := range p.Devices {
		item := types.RackDevice{Name: d.Label, Rack: racks[d.Label], BMC: types.BMC{Serial: d.Serial, MAC: d.MAC, Address: d.IP, Port: d.Port}}
		switch d.Kind {
		case "gb200-nvl-switch-tray", "vera-rubin-nvl-switch-tray":
			item.Role = "nvlink-switch-tray"
			item.NVOS = d.NVOSIP
			item.NVOSMAC = d.NVOSMAC
			item.NVOSPorts = []int{d.NVUEPort, d.SSHPort, d.NMXCPort}
			// Plans sort equipment by label. Number switch trays within each rack.
			index := switchIndices[item.Rack]
			item.NVOSTrayIndex = &index
			item.NVOSRackSerial = rackTopologySerial(item.Rack)
			switchIndices[item.Rack]++
		case "gb200-power-shelf-33kw", "vera-rubin-power-shelf-110kw":
			item.Role = "power-shelf"
		default:
			continue
		}
		devices = append(devices, item)
	}
	return devices
}
