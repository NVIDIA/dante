// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
)

func TestStratumSIMDatasetModel(t *testing.T) {
	manifest := StratumSIMDataset{Equipment: []StratumSIMDatasetEquipment{
		{Label: "rack-a", Type: "nvl72-rack", Enabled: true},
		{Label: "tray-a", Type: "vr-compute-tray", Container: "rack-a", Parent: "power-feed", Enabled: true,
			Protocols: []StratumSIMDatasetProtocol{{Type: "Redfish", Port: 20001}}},
		{Label: "switch-a", Type: "nvlink-switch-tray", Container: "rack-a", Enabled: true,
			Protocols: []StratumSIMDatasetProtocol{{Type: "Redfish", Port: 20002}}},
	}}
	hardware := []StratumSIMDatasetHardware{
		{Label: "tray-a", Type: "vr-compute-tray", BMCMACs: []string{"aa:bb:cc:dd:ee:01"}, RedfishAddress: "0.0.0.0", RedfishPort: 10048,
			Systems: []StratumSIMDatasetSystem{{URI: "/redfish/v1/Systems/HGX_Baseboard_0", Serial: "STRATUMSIM-SOURCE-TRAY-SERIAL", Model: "VeraRubin"}}},
		{Label: "switch-a", Type: "nvlink-switch-tray", BMCMACs: []string{"aa:bb:cc:dd:ee:01"}, RedfishAddress: "0.0.0.0", RedfishPort: 10049},
	}
	model, err := ModelStratumSIMDataset(manifest, hardware)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Devices) != 2 || len(model.Assumptions) == 0 {
		t.Fatalf("incomplete model: %+v", model)
	}
	sw, host := model.Devices[0], model.Devices[1]
	if sw.Role != "switch" || sw.HostMAC != "" || sw.SystemUUID != "" || host.Role != "host" || host.Rack != "rack-a" {
		t.Fatalf("incorrect role mapping: %+v", model.Devices)
	}
	if !reflect.DeepEqual(host.SourceSystem, hardware[0].Systems[0]) || host.BMCMAC == hardware[0].BMCMACs[0] || host.BMCMAC == sw.BMCMAC || host.HostMAC == host.BMCMAC {
		t.Fatal("source changed or modeled identities were reused")
	}
	if _, err := uuid.Parse(host.SystemUUID); err != nil {
		t.Fatal(err)
	}
	if host.RedfishPort != 10048 || host.SourceRedfishPort != 20001 || host.BMCAddress != "198.19.78.33" {
		t.Fatal("routing used source rather than observed runtime listener")
	}
	manifest.SHA256 = "formatting-only-change"
	reordered, err := ModelStratumSIMDataset(manifest, []StratumSIMDatasetHardware{hardware[1], hardware[0]})
	if err != nil || !reflect.DeepEqual(model, reordered) {
		t.Fatalf("identities changed with ordering or source formatting: %v", err)
	}
	if _, err := ModelStratumSIMDataset(manifest, append(hardware, hardware[0])); err == nil {
		t.Fatal("accepted duplicate hardware")
	}
	hardware[0].Systems = append(hardware[0].Systems, hardware[0].Systems[0])
	if _, err := ModelStratumSIMDataset(manifest, hardware); err == nil {
		t.Fatal("silently selected one of multiple source systems")
	}
}
