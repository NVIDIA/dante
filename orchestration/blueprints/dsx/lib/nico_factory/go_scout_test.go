// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/simscout"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"strings"
	"testing"
)

func TestGoScoutCatalogUsesSupportedPluginAPIAndExactImage(t *testing.T) {
	r, _, _ := prepared(t)
	r.GoScoutImage = "registry.example/scout@sha256:" + strings.Repeat("a", 64)
	r.ValidationCatalogTag = "dante-simulation"
	r.SharedSiteAgentNamespace = "nico-rest"
	calls := []string{}
	c := Client{RPC: func(_ context.Context, name string, p map[string]any) (map[string]any, error) {
		calls = append(calls, name)
		switch name {
		case "GetMachineValidationTests":
			return map[string]any{"tests": []any{}}, nil
		case "AddMachineValidationTest":
			if p["supported_platforms"] != nil {
				t.Fatal("simulator validation must not match a physical SKU", p)
			}
			plugin := obj(p["plugin"])
			if plugin["image"] != r.GoScoutImage || plugin["type"] != "container" || p["command"] != nil || p["is_enabled"] != nil {
				t.Fatal("legacy or unpinned plugin mutation", p)
			}
			return map[string]any{"testId": "synthetic-probe", "version": "V1"}, nil
		case "MachineValidationTestVerfied", "MachineValidationTestEnableDisableTest":
			if p["test_id"] != "synthetic-probe" || p["version"] != "V1" {
				t.Fatal("wrong revision", p)
			}
		}
		return map[string]any{}, nil
	}}
	if e := c.ensureGoScoutCatalog(context.Background(), r); e != nil {
		t.Fatal(e)
	}
	if len(calls) != 4 {
		t.Fatal(calls)
	}
}
func TestGoScoutCannotAdoptLegacyHostScoutState(t *testing.T) {
	r, s, records := prepared(t)
	c := Client{RPC: fakeRPC(records)}
	legacy, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	r.GoScoutImage = "registry.example/scout@sha256:" + strings.Repeat("a", 64)
	r.GoScoutWorkers = 8
	r.ValidationCatalogTag = "dante-simulation"
	modern, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	if modern.Fingerprint == legacy.Fingerprint {
		t.Fatal("host Scout ownership modes overlap")
	}
}

func TestFleetReadinessRequiresEverySourceOwnedHostAndDPU(t *testing.T) {
	p := plan{Devices: []device{{Label: "host-1", Kind: "gb200-compute-tray", HostIP: "198.19.0.1", HostMAC: "02:00:00:00:00:01"}, {Label: "dpu-1", HostIP: "198.20.0.1", HostMAC: "02:00:00:00:00:02"}}}
	ingested := false
	c := Client{RPC: func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
		if name == "FindInterfaces" {
			return map[string]any{"interfaces": []any{map[string]any{"address": []any{"198.19.0.1"}, "macAddress": "02:00:00:00:00:01", "machineId": map[string]any{"id": "host-id"}}, map[string]any{"address": []any{"198.20.0.1"}, "macAddress": "02:00:00:00:00:02", "machineId": map[string]any{"id": "dpu-id"}}}}, nil
		}
		return map[string]any{"machines": []any{map[string]any{"id": map[string]any{"id": "host-id"}, "state": "Ready", "config": map[string]any{"dpf": map[string]any{"enabled": true, "usedForIngestion": ingested}}}, map[string]any{"id": map[string]any{"id": "dpu-id"}, "state": "Ready"}}}, nil
	}}
	if e := c.waitFleetReady(context.Background(), p, false); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.waitFleetReady(ctx, p, true); err == nil {
		t.Fatal("DPF intent was accepted as completed ingestion")
	}
	ingested = true
	if err := c.waitFleetReady(context.Background(), p, true); err != nil {
		t.Fatal(err)
	}
	p.Devices[1].HostMAC = "02:00:00:00:00:03"
	if e := c.waitFleetReady(context.Background(), p, false); e == nil {
		t.Fatal("changed source identity accepted")
	}
}

func TestGoScoutAcceptsCanonicalDiscoveryPayload(t *testing.T) {
	yes := true
	payload, err := stratumsim.SimulatedScoutDiscovery(stratumsim.StratumSIMNICoIdentity{ChassisSerialNumber: "sim-serial", ExpectedSerialNumber: "sim-serial", HostMACAddress: "02:00:00:00:00:01", MachineArchitecture: "AARCH64", ProductName: "gb200-compute-tray"}, "source-interface")
	if err != nil {
		t.Fatal(err)
	}
	c := simscout.Config{Simulation: &yes, Endpoint: "https://core.example:1079", CAFile: "/trust/core-ca.pem", HardwareURL: "http://hardware.example:8088", HardwareGeneration: 1, HardwareRevision: "sha256:" + strings.Repeat("a", 64), ProbeImage: "registry.example/scout@sha256:" + strings.Repeat("b", 64), CatalogTag: "workshop", Hosts: []simscout.Host{{Label: "host", SourceIP: "10.224.0.1", InterfaceID: "source-interface", Serial: "sim-serial", MAC: "02:00:00:00:00:01", Discovery: payload}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCompatibilityProxyUpgradeKeepsScoutIdentity(t *testing.T) {
	r, s, records := prepared(t)
	r.GoScoutImage = "registry.example/scout@sha256:" + strings.Repeat("a", 64)
	r.GoScoutWorkers = 8
	r.ValidationCatalogTag = "workshop"
	c := Client{RPC: fakeRPC(records)}
	before, err := c.makePlan(context.Background(), r, s)
	if err != nil {
		t.Fatal(err)
	}
	r.CompatibilityProxyImage = "registry.example/proxy@sha256:" + strings.Repeat("b", 64)
	r.NMXCHelloMinor = 4
	after, err := c.makePlan(context.Background(), r, s)
	if err != nil {
		t.Fatal(err)
	}
	if before.Fingerprint != after.Fingerprint {
		t.Fatal("protocol-only upgrade changed machine/Scout identity")
	}
	if compatibilityProxyImage(r) != r.CompatibilityProxyImage || configuredFleetRoutes(r, after)["nmxc_hello_minor"] != uint32(4) {
		t.Fatal("explicit proxy selection lost")
	}
	if r.GoScoutImage != "registry.example/scout@sha256:"+strings.Repeat("a", 64) {
		t.Fatal("Scout image changed")
	}
}

func TestReadyDPUExplorationLockout(t *testing.T) {
	d := device{Parent: "host", HostIP: "10.0.0.5", IP: "198.18.0.1", MAC: "02:00:00:00:00:01", Serial: "DPU-1", Label: "dpu-1"}
	for _, tc := range []struct {
		name, failure, mac, liveSerial string
		wantErr                        bool
		calls                          string
	}{
		{"healthy", "", d.MAC, d.Serial, false, "GetSiteExplorationReport"},
		{"verified lockout", "AvoidLockout", d.MAC, d.Serial, false, "GetSiteExplorationReport Explore ClearSiteExplorationError RefreshEndpointReport"},
		{"expired session", "IntermittentUnauthorized", d.MAC, d.Serial, false, "GetSiteExplorationReport RefreshEndpointReport"},
		{"unrelated error", "ConnectionTimeout", d.MAC, d.Serial, true, "GetSiteExplorationReport"},
		{"lockout during discovery", "AvoidLockout", d.MAC, d.Serial, false, "GetSiteExplorationReport Align Explore ClearSiteExplorationError RefreshEndpointReport"},
		{"wrong interface", "AvoidLockout", "02:00:00:00:00:02", d.Serial, true, "GetSiteExplorationReport"},
		{"wrong device", "AvoidLockout", d.MAC, "other", true, "GetSiteExplorationReport Explore"},
		{"refresh pending", "AvoidLockout", d.MAC, d.Serial, true, "GetSiteExplorationReport Explore ClearSiteExplorationError RefreshEndpointReport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			live := map[string]any{"endpointType": "Bmc", "systems": []any{map[string]any{"serialNumber": tc.liveSerial}}}
			state := "Complete"
			var repairs map[string]bool
			if tc.name == "lockout during discovery" {
				state = "InitialBmcReset"
				repairs = map[string]bool{}
			}
			c := Client{RPC: func(_ context.Context, method string, payload map[string]any) (map[string]any, error) {
				calls = append(calls, method)
				if method != "GetSiteExplorationReport" && payload["ipAddress"] != d.IP {
					t.Fatal("incorrect BMC address")
				}
				switch method {
				case "GetSiteExplorationReport":
					report := map[string]any{"endpointType": "Bmc"}
					if tc.failure != "" {
						report["lastExplorationError"] = `{"Type":"` + tc.failure + `"}`
					}
					return map[string]any{"endpoints": []any{map[string]any{"address": d.IP, "preingestionState": state, "report": report}}}, nil
				case "Explore":
					return live, nil
				case "RefreshEndpointReport":
					return map[string]any{"address": d.IP, "report": live, "explorationRequested": tc.name == "refresh pending"}, nil
				default:
					return nil, nil
				}
			}}
			c.AlignDPUCredential = func(_ context.Context, mac, addr string, port int) error {
				if mac != d.MAC || addr != "10.0.0.1" {
					t.Fatal("wrong simulator endpoint")
				}
				calls = append(calls, "Align")
				return nil
			}
			p := plan{Devices: []device{d}, Simulator: stratumsim.Result{Devices: []stratumsim.Device{{Label: d.Label, BMC: &stratumsim.Endpoint{Address: "10.0.0.1"}}}}}
			err := c.checkDPUExploration(context.Background(), p, map[string]map[string]any{d.IP: {"macAddress": tc.mac}}, repairs)
			if repairs != nil && !repairs[d.IP] {
				t.Fatal("missing bootstrap recovery receipt")
			}
			if (err != nil) != tc.wantErr || strings.Join(calls, " ") != tc.calls {
				t.Fatalf("calls %v, error %v", calls, err)
			}
		})
	}
}
