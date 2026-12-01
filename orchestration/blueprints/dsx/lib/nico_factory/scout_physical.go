// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import "fmt"

// physicalAgentEquipment retains the selected devices' physical ancestors so
// native admission can validate the real rack and power graph. DPU health uses
// a loopback Redfish model; the separate hardware simulator serves BMCs.
func physicalAgentEquipment(source map[string]any, agents []any, devices []device) ([]any, error) {
	declared := map[string]map[string]any{}
	for _, raw := range array(source["equipment"]) {
		item := obj(raw)
		declared[str(item["label"])] = item
	}
	replacements := map[string]map[string]any{}
	physical := false
	for _, raw := range agents {
		item := obj(raw)
		replacements[str(item["label"])] = item
		physical = physical || item["type"] == "gb200-compute-tray"
	}
	if !physical {
		return agents, nil
	}
	selected := map[string]bool{}
	queue := []string{}
	for _, d := range devices {
		queue = append(queue, d.Label)
	}
	for len(queue) > 0 {
		label := queue[0]
		queue = queue[1:]
		if selected[label] {
			continue
		}
		item, exists := declared[label]
		if !exists {
			return nil, fmt.Errorf("native agent physical graph references missing equipment: %s", label)
		}
		selected[label] = true
		for _, key := range []string{"container", "parent"} {
			if ancestor := str(item[key]); ancestor != "" {
				queue = append(queue, ancestor)
			}
		}
	}
	result := []any{}
	for _, raw := range array(source["equipment"]) {
		original := obj(raw)
		label := str(original["label"])
		if !selected[label] {
			continue
		}
		item := map[string]any{"protocols": []any{}}
		for _, key := range []string{"label", "name", "type", "container", "parent", "hardware", "storage_media", "hardware_identity"} {
			if value, exists := original[key]; exists {
				item[key] = value
			}
		}
		for _, key := range []string{"children", "attachments"} {
			if _, exists := original[key]; !exists {
				continue
			}
			values := []any{}
			for _, value := range array(original[key]) {
				target := str(value)
				if key == "attachments" {
					target = str(obj(value)["equipment"])
				}
				if selected[target] {
					values = append(values, value)
				}
			}
			item[key] = values
		}
		if agent := replacements[label]; agent != nil {
			for _, key := range []string{"management_interfaces", "dmi", "forge_agent"} {
				item[key] = agent[key]
			}
			if item["type"] == "bluefield-dpu" && obj(agent["forge_agent"])["role"] == "dpu" {
				// Native DPU health reads the admitted BMC model. Stratum's
				// port_map mode binds its internal listener only on loopback.
				item["protocols"] = []any{map[string]any{"type": "Redfish", "endpoint_mode": "port_map", "address": "127.0.0.1", "port": 0, "scheme": "http"}}
			}
		}
		result = append(result, item)
	}
	return result, nil
}
