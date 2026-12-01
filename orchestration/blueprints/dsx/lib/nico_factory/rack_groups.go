// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
)

// SimulatorRackGroup translates the same prepared NVIDIA inventory used by
// Stratum and REST. No database writes or physical inventory are manufactured.
func SimulatorRackGroup(r factorytypes.SiteRequest, topology, protocol string, records []nico.ExpectedResourceSpec) (map[string]any, error) {
	if r.RackProductFamily != "gb200" || protocol != "NVLINK_V5" || topology == "" || len(topology) > 128 || strings.TrimSpace(topology) != topology {
		return nil, fmt.Errorf("rack-group simulation requires an explicit GB200 topology and NVLINK_V5")
	}
	profile := strings.ToUpper(topology) + "_NVIDIA"
	if r.RackProfileID != profile {
		return nil, fmt.Errorf("rack_profile_id must match Core's derived NVIDIA profile %s", profile)
	}
	racks := map[string][]any{}
	for _, record := range records {
		if record.Kind != nico.ExpectedRackResource {
			continue
		}
		if record.RackID == "" || record.Desired["rackProfileId"] != profile {
			return nil, fmt.Errorf("prepared rack profile does not match the simulator site")
		}
		if _, exists := racks[record.RackID]; exists {
			return nil, fmt.Errorf("duplicate prepared rack")
		}
		racks[record.RackID] = []any{}
	}
	if len(racks) == 0 {
		return nil, fmt.Errorf("rack-group registration requires prepared racks")
	}
	// Per-capability indices follow the stable serial ordering of source inventory.
	sorted := append([]nico.ExpectedResourceSpec(nil), records...)
	sort.Slice(sorted, func(i, j int) bool {
		a, _ := json.Marshal(sorted[i].Desired)
		b, _ := json.Marshal(sorted[j].Desired)
		return string(a) < string(b)
	})
	counts := map[string]map[string]int{}
	seen := map[string]bool{}
	for _, record := range sorted {
		kind, key := "", ""
		switch record.Kind {
		case nico.ExpectedMachineResource:
			kind, key = "Compute", "chassisSerialNumber"
		case nico.ExpectedSwitchResource:
			kind, key = "Switch", "switchSerialNumber"
		case nico.ExpectedPowerShelfResource:
			kind, key = "PowerShelf", "shelfSerialNumber"
		case nico.ExpectedRackResource:
			continue
		default:
			return nil, fmt.Errorf("unsupported group inventory resource")
		}
		rack, id := str(record.Desired["rackId"]), str(record.Desired[key])
		if _, ok := racks[rack]; !ok || id == "" || seen[id] {
			return nil, fmt.Errorf("rack-group device has missing, duplicate or undeclared source identity")
		}
		seen[id] = true
		if counts[rack] == nil {
			counts[rack] = map[string]int{}
		}
		index := counts[rack][kind]
		counts[rack][kind]++
		racks[rack] = append(racks[rack], map[string]any{"type": kind, "manufacturer": "NVIDIA", "id": id, "cartridgeIndex": index})
	}
	labels := []string{}
	for label := range racks {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	members := []any{}
	for _, label := range labels {
		count := counts[label]
		if count["Compute"] != r.RackComputeCount || count["Switch"] != r.RackSwitchCount || count["PowerShelf"] != r.RackPowerShelfCount || count["PowerShelf"] == 0 {
			return nil, fmt.Errorf("rack-group counts do not match the configured profile for %s", label)
		}
		members = append(members, map[string]any{"rackId": map[string]any{"id": label}, "members": racks[label]})
	}
	return map[string]any{"rackGroupId": map[string]any{"id": r.Name + "-rack-group"}, "topology": topology, "protocol": protocol, "metadata": map[string]any{"name": "DANTE simulated rack group " + r.Name}, "racks": members}, nil
}

// EnsureSimulatorRackGroup reconciles only the exact declaration owned by this
// dedicated site. It never changes an existing group's membership or profile.
func (c Client) EnsureSimulatorRackGroup(ctx context.Context, wanted map[string]any) error {
	if c.DryRun {
		return nil
	}
	if c.RPC == nil {
		return fmt.Errorf("rack-group reconciliation requires an authenticated Core client")
	}
	reply, err := c.RPC(ctx, "GetAllExpectedRackGroups", map[string]any{})
	if err != nil {
		return err
	}
	id := str(obj(wanted["rackGroupId"])["id"])
	labels := map[string]bool{}
	for _, raw := range array(wanted["racks"]) {
		labels[str(obj(obj(raw)["rackId"])["id"])] = true
	}
	found := false
	for _, raw := range array(reply["expectedRackGroups"]) {
		group := obj(raw)
		if str(obj(group["rackGroupId"])["id"]) == id {
			if found || !sameRackGroup(group, wanted) {
				return fmt.Errorf("existing simulator rack group differs from source; refusing to overwrite")
			}
			found = true
			continue
		}
		for _, rack := range array(group["racks"]) {
			if labels[str(obj(obj(rack)["rackId"])["id"])] {
				return fmt.Errorf("source rack already belongs to another rack group")
			}
		}
	}
	if found {
		return nil
	}
	if _, err = c.RPC(ctx, "AddExpectedRackGroup", wanted); err != nil {
		return err
	}
	actual, err := c.RPC(ctx, "GetExpectedRackGroup", map[string]any{"rack_group_id": id})
	if err != nil {
		return err
	}
	if !sameRackGroup(actual, wanted) {
		return fmt.Errorf("rack-group readback differs from the prepared source")
	}
	return nil
}
func sameRackGroup(actual, wanted map[string]any) bool {
	project := func(v map[string]any) []byte {
		out := map[string]any{}
		for _, key := range []string{"rackGroupId", "topology", "protocol", "racks"} {
			out[key] = v[key]
		}
		out["name"] = obj(v["metadata"])["name"]
		b, _ := json.Marshal(out)
		return b
	}
	return bytes.Equal(project(actual), project(wanted))
}

// CheckWorkshopRackProfile reads the active Core configuration before declaring
// any equipment on a shared site.
func (c Client) CheckWorkshopRackProfile(ctx context.Context, r factorytypes.SiteRequest) error {
	reply, err := c.RPC(ctx, "ListRackProfiles", map[string]any{})
	if err != nil {
		return err
	}
	for _, raw := range array(reply["rackProfiles"]) {
		row := obj(raw)
		if obj(row["rackProfileId"])["id"] != r.RackProfileID {
			continue
		}
		caps := obj(obj(row["profile"])["capabilities"])
		for kind, want := range map[string]int{"compute": r.RackComputeCount, "switch": r.RackSwitchCount, "powerShelf": r.RackPowerShelfCount} {
			if got := obj(caps[kind])["count"]; got != float64(want) && got != want {
				return fmt.Errorf("existing rack profile %s requires %v %s components, fixture declares %d", r.RackProfileID, got, kind, want)
			}
		}
		return nil
	}
	return fmt.Errorf("existing Core has no active rack profile %s", r.RackProfileID)
}

// EnsureWorkshopRacks creates the group’s rack prerequisites through native Core.
// All readbacks check both the derived profile and the declaring group.
func (c Client) EnsureWorkshopRacks(ctx context.Context, profile string, group map[string]any) error {
	groupID := str(obj(group["rackGroupId"])["id"])
	inspect := func() (map[string]bool, error) {
		reply, err := c.RPC(ctx, "GetAllExpectedRacks", map[string]any{})
		if err != nil {
			return nil, err
		}
		present := map[string]bool{}
		for _, v := range array(reply["expectedRacks"]) {
			rack := obj(v)
			id := str(obj(rack["rackId"])["id"])
			for _, expected := range array(group["racks"]) {
				if obj(obj(expected)["rackId"])["id"] != id {
					continue
				}
				if present[id] || obj(rack["rackGroupId"])["id"] != groupID || obj(rack["rackProfileId"])["id"] != profile {
					return nil, fmt.Errorf("existing workshop rack %s conflicts with its group or profile", id)
				}
				present[id] = true
			}
		}
		return present, nil
	}
	present, err := inspect()
	if err != nil {
		return err
	}
	for _, v := range array(group["racks"]) {
		id := str(obj(obj(v)["rackId"])["id"])
		if present[id] {
			continue
		}
		_, writeErr := c.RPC(ctx, "AddExpectedRack", map[string]any{"rackId": map[string]any{"id": id}, "metadata": map[string]any{"name": id}})
		present, err = inspect()
		if err != nil {
			return err
		}
		if !present[id] {
			if writeErr != nil {
				return writeErr
			}
			return fmt.Errorf("Core did not return expected rack %s", id)
		}
	}
	return nil
}
