// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// startScoutModels starts only the native DPUs' internal models. Loading a
// configuration admits Forge agents but does not start protocol adapters.
// Inspect running state before each start so recovery never reloads the fleet.
func (c Client) startScoutModels(ctx context.Context, base string, equipment []any) error {
	wanted := map[string]bool{}
	for _, raw := range equipment {
		item := obj(raw)
		if item["type"] == "bluefield-dpu" && obj(item["forge_agent"])["role"] == "dpu" {
			wanted[str(item["label"])] = false
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for page := 1; ; page++ {
		if page > 501 {
			return fmt.Errorf("bounded scan exceeded for Scout model inventory")
		}
		response, err := c.request(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/simulators?page=%d&per_page=200", base, page), nil)
		if err != nil {
			return err
		}
		data := obj(response["data"])
		items, ok := data["simulators"].([]any)
		if response["success"] != true || !ok {
			return fmt.Errorf("invalid Scout model inventory")
		}
		for _, raw := range items {
			item := obj(raw)
			label := str(item["label"])
			if _, selected := wanted[label]; !selected {
				continue
			}
			running, valid := item["running"].(bool)
			if seen[label] || item["equipment_type"] != "bluefield-dpu" || !valid {
				return fmt.Errorf("conflicting Scout device model identity: %s", label)
			}
			seen[label], wanted[label] = true, running
		}
		if len(items) < 200 {
			break
		}
	}
	if len(seen) != len(wanted) {
		return fmt.Errorf("missing native DPU device model in Scout inventory")
	}
	labels := make([]string, 0, len(wanted))
	for label := range wanted {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	ports := map[float64]bool{}
	for _, label := range labels {
		path := base + "/api/v1/simulators/" + url.PathEscape(label)
		if !wanted[label] {
			response, err := c.request(ctx, http.MethodPost, path+"/start", nil)
			if err != nil {
				return fmt.Errorf("observed-state recovery required for Scout model start; configuration was not replayed: %w", err)
			}
			if response["success"] != true {
				return fmt.Errorf("rejected Scout device model start")
			}
		}
		response, err := c.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		detail := obj(response["data"])
		connections := array(detail["connections"])
		if response["success"] != true || detail["label"] != label || detail["equipment_type"] != "bluefield-dpu" || detail["running"] != true || len(connections) != 1 {
			return fmt.Errorf("inactive Scout DPU device model: %s", label)
		}
		connection := obj(connections[0])
		port, valid := connection["port"].(float64)
		state := str(connection["state"])
		if !strings.EqualFold(str(connection["protocol"]), "Redfish") || connection["address"] != "127.0.0.1" || !valid || port < 1 || port > 65535 || port != float64(int(port)) || ports[port] || (state != "" && state != "available" && state != "listening" && state != "running" && state != "ready") {
			return fmt.Errorf("invalid internal listener for Scout DPU model: %s", label)
		}
		ports[port] = true
	}
	return nil
}
