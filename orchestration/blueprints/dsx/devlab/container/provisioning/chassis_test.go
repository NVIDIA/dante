// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"fmt"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
)

func TestNVL72ComputePositionsUseBothBanksAndPairDPUs(t *testing.T) {
	p := plan{}
	for i := 0; i < 18; i++ {
		name := fmt.Sprintf("host-%02d", i+1)
		p.Devices = append(p.Devices, device{Label: name, Kind: "gb200-compute-tray"})
		p.Simulator.Devices = append(p.Simulator.Devices, stratumsim.Device{Label: name, Rack: "rack"})
		for d := 0; d < 2; d++ {
			p.Devices = append(p.Devices, device{Label: fmt.Sprintf("%s-dpu-%d", name, d), Kind: "bluefield-dpu", Parent: name})
		}
	}
	pairs, err := chassisPairs(p)
	if err != nil || len(pairs) != 36 {
		t.Fatalf("paired NVL72 inventory: %d, %v", len(pairs), err)
	}
	for i, pair := range pairs {
		if pair.RackSerial == "" || pair.RackSerial != pairs[0].RackSerial {
			t.Fatal("compute trays in one rack must share its topology serial")
		}
		position := uint8(i/2 + 11)
		if i/2 >= 8 {
			position += 9
		}
		if pair.RackPosition == nil || *pair.RackPosition != position {
			t.Fatalf("%s: incorrect compute bank position: %v, want %d", pair.Name, pair.RackPosition, position)
		}
	}
	p.Devices = append(p.Devices, device{Label: "switch", Kind: "gb200-nvl-switch-tray"})
	p.Simulator.Devices = append(p.Simulator.Devices, stratumsim.Device{Label: "switch", Rack: "rack"})
	if devices := rackDevices(p); len(devices) != 1 || devices[0].NVOSRackSerial != pairs[0].RackSerial {
		t.Fatal("switch and compute topology must share the same rack serial")
	}
}

func TestChassisNVLinkPeerRequiresOneSwitchInHostRack(t *testing.T) {
	p := plan{Devices: []device{
		{Kind: "gb200-compute-tray", Label: "tray"},
		{Kind: "bluefield-dpu", Label: "worker", Parent: "tray"},
		{Kind: "gb200-nvl-switch-tray", Label: "sw1", IP: "198.18.0.7", NVOSIP: "198.18.15.254"},
		{Kind: "gb200-nvl-switch-tray", Label: "sw2"},
	}}
	p.Simulator.Devices = []stratumsim.Device{{Label: "tray", Rack: "rack-1"}, {Label: "sw1", Rack: "rack-1"}, {Label: "sw2", Rack: "rack-2"}}
	pairs, err := chassisPairs(p)
	if err != nil {
		t.Fatal(err)
	}
	peer := pairs[0].NVLink
	if peer == nil || peer.Rack != "rack-1" || peer.Switch != "sw1" || peer.BMC != "198.18.0.7" || peer.NVOS != "198.18.15.254" {
		t.Fatalf("unexpected peer: %+v", peer)
	}
	p.Simulator.Devices[2].Rack = "rack-1"
	pairs, err = chassisPairs(p)
	if err != nil || pairs[0].NVLink != nil {
		t.Fatalf("ambiguous backplane: %+v, %v", pairs, err)
	}

	p.Fabric = map[string]chassisFabric{"tray": {Switch: "sw2"}}
	pairs, err = chassisPairs(p)
	if err != nil || pairs[0].NVLink == nil || pairs[0].NVLink.Switch != "sw2" {
		t.Fatalf("explicit peer in multi-switch rack: %+v, %v", pairs, err)
	}
	p.Simulator.Devices[2].Rack = "rack-2"
	if _, err = chassisPairs(p); err == nil {
		t.Fatal("accepted switch in other rack")
	}
}

func TestRackDevicesRouteBMCAndNVOSViaTheirOwnRelays(t *testing.T) {
	p := plan{Devices: []device{
		{Label: "switch", Kind: "gb200-nvl-switch-tray", Serial: "tray-01", IP: "198.18.0.7", Port: 17004, NVOSIP: "198.18.15.254", NVUEPort: 25000, SSHPort: 25001, NMXCPort: 25002},
		{Label: "shelf", Kind: "gb200-power-shelf-33kw", Serial: "shelf-01", IP: "198.18.0.8", Port: 17000},
		{Label: "host", Kind: "gb200-compute-tray", IP: "198.18.0.4"},
	}, ChassisRelays: map[string]string{"198.18.0.7": "10.0.0.7", "198.18.0.8": "10.0.0.8", "198.18.0.4": "10.0.0.4"}}
	p.Simulator.Devices = []stratumsim.Device{{Label: "switch", Rack: "rack"}, {Label: "shelf", Rack: "rack"}}
	devices := rackDevices(p)
	if devices[0].NVOSTrayIndex == nil || *devices[0].NVOSTrayIndex != 0 || devices[1].NVOSTrayIndex != nil {
		t.Fatalf("switch tray index missing or assigned to a shelf: %+v", devices)
	}
	if len(devices) != 2 || devices[0].Name != "switch" || devices[0].Rack != "rack" || devices[0].Role != "nvlink-switch-tray" || len(devices[0].NVOSPorts) != 3 || devices[1].Role != "power-shelf" || devices[1].BMC.Serial != "shelf-01" {
		t.Fatalf("invalid rack devices: %+v", devices)
	}
	routes := fleetRoutes(p)
	for _, tc := range []struct {
		table, ip, host string
		port            int
	}{
		{"routes", "198.18.0.7", "10.0.0.7", 17004}, {"routes", "198.18.0.8", "10.0.0.8", 17000},
		{"routes", "198.18.15.254", "10.0.0.7", 25000}, {"ssh_routes", "198.18.15.254", "10.0.0.7", 25001},
		{"nmxc_routes", "198.18.15.254", "10.0.0.7", 25002},
	} {
		dst := obj(obj(routes[tc.table])[tc.ip])
		if dst["host"] != tc.host || dst["port"] != tc.port {
			t.Fatalf("unexpected %s route for %s: %v", tc.table, tc.ip, dst)
		}
	}
	ids := obj(routes["identities"])
	if obj(ids["198.18.0.7"])["chassis_power"] != nil || obj(ids["198.18.0.8"])["chassis_power"] != nil || obj(ids["198.18.0.4"])["chassis_power"] != true {
		t.Fatal("only compute and DPU resets should produce Incus power receipts")
	}
}
