// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"gopkg.in/yaml.v3"
	"os"
	"testing"
)

func TestAgentPhysicalGraphKeepsPowerAncestorsWithoutOtherHostsOrHardwareListeners(t *testing.T) {
	data, err := os.ReadFile("../../../../../devlab/racks/nvl72/equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var source map[string]any
	if err := yaml.Unmarshal(data, &source); err != nil {
		t.Fatal(err)
	}
	devices := []device{{Label: "nvl72-r01-host-01"}, {Label: "nvl72-r01-host-01-bf-a"}, {Label: "nvl72-r01-nvlink-01"}, {Label: "nvl72-r01-shelf-01"}}
	agents := []any{map[string]any{"label": "nvl72-r01-host-01", "type": "gb200-compute-tray", "forge_agent": map[string]any{"role": "scout"}}, map[string]any{"label": "nvl72-r01-host-01-bf-a", "type": "bluefield-dpu", "forge_agent": map[string]any{"role": "dpu"}}}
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
	for _, label := range []string{"nvl72-r01-utility", "nvl72-r01-ac", "nvl72-r01", "nvl72-r01-busbar", "nvl72-r01-shelf-01"} {
		if byLabel[label] == nil {
			t.Fatal("missing required physical ancestor", label)
		}
	}
	if len(byLabel) != 8 || byLabel["nvl72-r01-host-02"] != nil || byLabel["nvl72-r01-host-02-bf-a"] != nil {
		t.Fatal("included unselected hosts")
	}
	host := byLabel["nvl72-r01-host-01"]
	if host["parent"] != "nvl72-r01-busbar" || host["container"] != "nvl72-r01" || str(obj(array(host["attachments"])[0])["equipment"]) != "nvl72-r01-host-01-bf-a" {
		t.Fatal("lost selected physical attachment or power edge")
	}
	if len(array(byLabel["nvl72-r01-busbar"]["children"])) != 2 {
		t.Fatal("retained unselected power loads")
	}
}
