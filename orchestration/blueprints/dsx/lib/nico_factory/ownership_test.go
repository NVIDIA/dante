// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"strings"
	"testing"
)

func TestDPUOwnershipFollowsNativeDiscoverySequence(t *testing.T) {
	p := plan{Devices: []device{
		{Label: "host", HostIP: "10.224.0.1", HostMAC: "02:00:00:00:00:01"},
		{Label: "dpu", Parent: "host", IP: "198.18.0.1", MAC: "02:00:00:00:00:02", HostIP: "198.20.0.1", HostMAC: "02:00:00:00:00:03"},
	}}
	iface := func(ip, mac, id, association string) map[string]any {
		return map[string]any{"address": []any{ip}, "macAddress": mac, "machineId": map[string]any{"id": id}, "associationType": association}
	}
	for _, tt := range []struct {
		name                                            string
		bootstrap                                       bool
		bmcMAC, bmcID, sourceMAC, sourceID, association string
		wantOK, conflict                                bool
	}{
		{"bootstrap reserved source", true, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "", "NONE", true, false},
		{"bootstrap already associated", true, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "dpu-id", "MACHINE", true, false},
		{"completion requires source association", false, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "", "NONE", false, false},
		{"completion associated source", false, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "dpu-id", "MACHINE", true, false},
		{"missing BMC owner", true, p.Devices[1].MAC, "", p.Devices[1].HostMAC, "", "NONE", false, false},
		{"foreign BMC MAC", true, "02:ff:ff:ff:ff:ff", "dpu-id", p.Devices[1].HostMAC, "", "NONE", false, false},
		{"foreign source MAC", true, p.Devices[1].MAC, "dpu-id", "02:ff:ff:ff:ff:ff", "", "NONE", false, false},
		{"foreign source owner", true, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "other-id", "MACHINE", false, true},
		{"nonmachine association", true, p.Devices[1].MAC, "dpu-id", p.Devices[1].HostMAC, "", "SWITCH", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := Client{RPC: func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
				if name != "FindInterfaces" {
					t.Fatalf("unexpected mutation %s", name)
				}
				return map[string]any{"interfaces": []any{iface(p.Devices[0].HostIP, p.Devices[0].HostMAC, "host-id", "MACHINE"), iface(p.Devices[1].IP, tt.bmcMAC, tt.bmcID, "MACHINE"), iface(p.Devices[1].HostIP, tt.sourceMAC, tt.sourceID, tt.association)}}, nil
			}}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			var err error
			if tt.bootstrap {
				err = c.waitBootstrapOwnership(ctx, p)
			} else {
				err = c.waitOwnership(ctx, p)
			}
			if (err == nil) != tt.wantOK {
				t.Fatalf("err=%v, want success=%v", err, tt.wantOK)
			}
			if tt.conflict && !strings.Contains(err.Error(), "different machine") {
				t.Fatal(err)
			}
		})
	}
}
