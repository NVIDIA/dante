// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"strings"
	"testing"
)

func TestDirectSwitchReadinessUsesChassisSerial(t *testing.T) {
	tray := device{Kind: "gb200-nvl-switch-tray", Label: "switch", IP: "198.18.0.7", Serial: "tray-01"}
	r := Request{RedfishProviders: map[string]string{"nvlink-switch-tray": "rust"}}
	for _, test := range []struct {
		name, endpoint, chassisSerial, explorationError string
		wantReady                                       bool
	}{
		{name: "matched chassis", endpoint: "Bmc", chassisSerial: tray.Serial, wantReady: true},
		{name: "wrong serial", endpoint: "Bmc", chassisSerial: "other"},
		{name: "wrong endpoint", endpoint: "Host", chassisSerial: tray.Serial},
		{name: "failed exploration", endpoint: "Bmc", chassisSerial: tray.Serial, explorationError: "failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := Client{RPC: func(_ context.Context, name string, request map[string]any) (map[string]any, error) {
				switch name {
				case "FindInterfaces":
					return nil, nil
				case "Explore":
					if request["ipAddress"] != tray.IP {
						t.Fatalf("explored the wrong BMC: %v", request)
					}
					return map[string]any{
						"endpointType": test.endpoint, "lastExplorationError": test.explorationError,
						"systems": []any{map[string]any{}},
						"chassis": []any{map[string]any{"serialNumber": test.chassisSerial}},
					}, nil
				default:
					t.Fatalf("unexpected RPC: %s", name)
					return nil, nil
				}
			}}
			if err := c.waitFleetReadyWithNodes(context.Background(), plan{Devices: []device{tray}}, false, r); (err == nil) != test.wantReady {
				t.Fatalf("want ready=%v, got %v", test.wantReady, err)
			}
		})
	}
}

func TestDirectBMCServiceTargetsIncus(t *testing.T) {
	r := Request{Name: "rack", Namespace: "site", SharedSiteAgentNamespace: "site", RedfishProviders: map[string]string{"host-bmc": "rust", "dpu-bmc": "rust", "power-shelf": "rust"}}
	d := device{Kind: "gb200-compute-tray", Label: "host-1", Port: 17000, IP: "198.18.0.2", HostIP: "198.19.0.2"}
	tray := device{Kind: "gb200-nvl-switch-tray", Port: 17001, IP: "198.18.0.5"}
	shelf := device{Kind: "gb200-power-shelf-33kw", Label: "shelf-1", Port: 17002, IP: "198.18.0.6"}
	p := plan{Devices: []device{d, tray, shelf}, ChassisRelays: map[string]string{d.IP: "10.0.0.7", shelf.IP: "10.0.0.8"}}
	services, err := sharedProxyServices(r, p)
	if err != nil {
		t.Fatal(err)
	}
	if obj(services[0]["spec"])["selector"] != nil || obj(services[1]["spec"])["selector"] == nil || obj(services[2]["spec"])["selector"] != nil {
		t.Fatal("unexpected chassis, tray or shelf Service ownership")
	}
	slices, err := directBMCEndpoints(r, p)
	if err != nil || len(slices) != 2 {
		t.Fatal(slices, err)
	}
	if addr := obj(array(slices[0]["endpoints"])[0])["addresses"].([]string)[0]; addr != "10.0.0.7" {
		t.Fatal(addr)
	}
	if addr := obj(array(slices[1]["endpoints"])[0])["addresses"].([]string)[0]; addr != "10.0.0.8" {
		t.Fatal(addr)
	}
	routes := configuredFleetRoutes(r, p)
	if obj(routes["routes"])[d.IP] != nil || obj(routes["routes"])[tray.IP] == nil || obj(routes["routes"])[shelf.IP] != nil {
		t.Fatal(routes)
	}
	for _, core := range []bool{true, false} {
		if routes := fleetLocalRoutes(r, p, core); strings.Contains(routes, d.IP) || strings.Contains(routes, d.HostIP) || strings.Contains(routes, shelf.IP) || !strings.Contains(routes, tray.IP) {
			t.Fatal(routes)
		}
	}
	delete(p.ChassisRelays, d.IP)
	if _, err := directBMCEndpoints(r, p); err == nil {
		t.Fatal("missing Incus address accepted")
	}
}

func TestDirectSwitchUsesDistinctBMCAndNVOSAddresses(t *testing.T) {
	r := Request{Name: "rack", Namespace: "site", SharedSiteAgentNamespace: "site", RedfishProviders: map[string]string{"nvlink-switch-tray": "rust"}}
	d := device{Kind: "gb200-nvl-switch-tray", Label: "switch", Port: 17000, IP: "198.18.0.2", NVOSIP: "198.18.0.3", NVUEPort: 17001, SSHPort: 17002, NMXCPort: 17003}
	p := plan{Devices: []device{d}, ChassisRelays: map[string]string{d.IP: "10.0.0.7"}}
	services, err := sharedProxyServices(r, p)
	if err != nil || len(services) != 2 {
		t.Fatal(services, err)
	}
	nvos := obj(services[1]["spec"])
	if nvos["selector"] != nil || nvos["externalIPs"].([]string)[0] != d.NVOSIP {
		t.Fatal(nvos)
	}
	ports := nvos["ports"].([]map[string]any)
	if ports[0]["targetPort"] != 8443 || ports[1]["targetPort"] != 22 || ports[2]["targetPort"] != 9370 {
		t.Fatal(ports)
	}
	slices, err := directBMCEndpoints(r, p)
	if err != nil || len(slices) != 2 || len(array(slices[1]["ports"])) != 4 {
		t.Fatal(slices, err)
	}
	nmxt := obj(array(slices[1]["ports"])[3])
	if nmxt["name"] != "nmxt" || nmxt["port"] != 9352 {
		t.Fatal(nmxt)
	}
	routes := configuredFleetRoutes(r, p)
	for _, key := range []string{"routes", "ssh_routes", "nmxc_routes"} {
		if obj(routes[key])[d.NVOSIP] != nil || obj(routes[key])[d.IP] != nil {
			t.Fatal(routes)
		}
	}
}
