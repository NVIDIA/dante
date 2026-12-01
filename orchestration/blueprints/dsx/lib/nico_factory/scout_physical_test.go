// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"gopkg.in/yaml.v3"
	"os"
	"testing"
)

func TestAgentPhysicalGraphKeepsPowerAncestorsWithoutOtherHostsOrHardwareListeners(t *testing.T) {
	data, err := os.ReadFile("../../../../../docs/examples/dsx/nico-simulator-factory/workshop-equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var source map[string]any
	if err := yaml.Unmarshal(data, &source); err != nil {
		t.Fatal(err)
	}
	devices := []device{{Label: "workshop-host-1"}, {Label: "workshop-dpu-1"}, {Label: "workshop-nvlink-switch-1"}, {Label: "workshop-power-shelf-1"}}
	agents := []any{map[string]any{"label": "workshop-host-1", "type": "gb200-compute-tray", "forge_agent": map[string]any{"role": "scout"}}, map[string]any{"label": "workshop-dpu-1", "type": "bluefield-dpu", "forge_agent": map[string]any{"role": "dpu"}}}
	equipment, err := physicalAgentEquipment(source, agents, devices)
	if err != nil {
		t.Fatal(err)
	}
	byLabel := map[string]map[string]any{}
	for _, raw := range equipment {
		item := obj(raw)
		byLabel[str(item["label"])] = item
		if item["management_interfaces"] != nil {
			t.Fatal("copied a hardware listener or BMC network into the agent fleet")
		}
		protocols := array(item["protocols"])
		if item["type"] == "bluefield-dpu" {
			if len(protocols) != 1 {
				t.Fatal("native DPU agent lacks its loopback device model")
			}
			model := obj(protocols[0])
			if model["type"] != "Redfish" || model["endpoint_mode"] != "port_map" || model["address"] != "127.0.0.1" || model["port"] != 0 || model["scheme"] != "http" || len(model) != 5 {
				t.Fatal("DPU device model exposes a non-loopback listener or copies hardware configuration")
			}
		} else if len(protocols) != 0 {
			t.Fatal("copied a hardware protocol into a non-DPU agent device")
		}
	}
	for _, label := range []string{"workshop-utility", "workshop-ac-pdu", "workshop-rack-1", "workshop-busbar-1", "workshop-power-shelf-1"} {
		if byLabel[label] == nil {
			t.Fatal("missing required physical ancestor", label)
		}
	}
	if len(byLabel) != 8 || byLabel["workshop-host-2"] != nil || byLabel["workshop-dpu-2"] != nil {
		t.Fatal("included unselected hosts")
	}
	host := byLabel["workshop-host-1"]
	if host["parent"] != "workshop-busbar-1" || host["container"] != "workshop-rack-1" || str(obj(array(host["attachments"])[0])["equipment"]) != "workshop-dpu-1" {
		t.Fatal("lost selected physical attachment or power edge")
	}
	if len(array(byLabel["workshop-busbar-1"]["children"])) != 2 {
		t.Fatal("retained unselected power loads")
	}
}
