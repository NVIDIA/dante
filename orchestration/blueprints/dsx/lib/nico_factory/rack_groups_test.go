// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
)

func workshopRackGroup(t *testing.T) (map[string]any, []nico.ExpectedResourceSpec, factorytypes.SiteRequest) {
	t.Helper()
	dir := t.TempDir()
	source, e := os.ReadFile("../../../../../docs/examples/dsx/nico-simulator-factory/workshop-equipment.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "source.yaml"), source, 0600); e != nil {
		t.Fatal(e)
	}
	profile := "GB200_NVL72R1_C2G4_NVIDIA"
	_, e = PrepareInventory(factorytypes.InventoryRequest{Workspace: dir, DatasetFile: "source.yaml", OutputDataset: "prepared.yaml", OutputInventory: "expected.json", BMCNetwork: "198.18.32.0/24", HostNetwork: "198.19.32.0/24", BMCUsername: "test", BMCPassword: "test-only", NVOSUsername: "admin", NVOSPassword: "test-only", RackProfileID: profile}, false)
	if e != nil {
		t.Fatal(e)
	}
	records, e := nico.ReadExpectedInventory(filepath.Join(dir, "expected.json"))
	if e != nil {
		t.Fatal(e)
	}
	req := factorytypes.SiteRequest{Name: "workshop-core", RackProfileID: profile, RackProductFamily: "gb200", RackComputeCount: 3, RackSwitchCount: 1, RackPowerShelfCount: 1}
	group, e := SimulatorRackGroup(req, "gb200_nvl72r1_c2g4", "NVLINK_V5", records)
	if e != nil {
		t.Fatal(e)
	}
	return group, records, req
}
func TestRackGroupUsesPreparedWorkshopIdentities(t *testing.T) {
	group, records, req := workshopRackGroup(t)
	racks := array(group["racks"])
	if len(racks) != 1 || obj(obj(racks[0])["rackId"])["id"] != "workshop-rack-1" {
		t.Fatal("wrong rack membership")
	}
	ids := map[string]bool{}
	counts := map[string]int{}
	for _, raw := range array(obj(racks[0])["members"]) {
		m := obj(raw)
		ids[str(m["id"])] = true
		counts[str(m["type"])]++
		if m["manufacturer"] != "NVIDIA" || m["cartridgeIndex"] == nil {
			t.Fatal("missing declared member location")
		}
	}
	if len(ids) != 5 || counts["Compute"] != 3 || counts["Switch"] != 1 || counts["PowerShelf"] != 1 {
		t.Fatal("wrong group counts", counts)
	}
	for _, r := range records {
		for _, key := range []string{"chassisSerialNumber", "switchSerialNumber", "shelfSerialNumber"} {
			if id := str(r.Desired[key]); id != "" && !ids[id] {
				t.Fatal("prepared identity omitted", id)
			}
		}
	}
	req.RackComputeCount = 18
	if _, e := SimulatorRackGroup(req, "gb200_nvl72r1_c2g4", "NVLINK_V5", records); e == nil {
		t.Fatal("full-rack counts accepted for reduced source")
	}
	req.RackComputeCount = 3
	req.RackProfileID = "WORKSHOP_3_1_1"
	if _, e := SimulatorRackGroup(req, "gb200_nvl72r1_c2g4", "NVLINK_V5", records); e == nil {
		t.Fatal("profile disagrees with NICo derivation")
	}
}
func TestRackGroupReconciliationChecksOwnershipAndReadback(t *testing.T) {
	group, _, _ := workshopRackGroup(t)
	for _, mode := range []string{"create", "existing", "foreign", "changed", "bad-readback", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			c := Client{DryRun: mode == "dry-run", RPC: func(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
				calls++
				switch name {
				case "GetAllExpectedRackGroups":
					if mode == "create" || mode == "bad-readback" {
						return map[string]any{}, nil
					}
					b, _ := json.Marshal(group)
					var existing map[string]any
					_ = json.Unmarshal(b, &existing)
					if mode == "foreign" {
						existing["rackGroupId"] = map[string]any{"id": "another-owner"}
					}
					if mode == "changed" {
						existing["topology"] = "another-topology"
					}
					return map[string]any{"expectedRackGroups": []any{existing}}, nil
				case "AddExpectedRackGroup":
					if mode != "create" && mode != "bad-readback" {
						t.Fatal("overwrote existing group")
					}
					return map[string]any{}, nil
				case "GetExpectedRackGroup":
					if mode == "bad-readback" {
						return map[string]any{}, nil
					}
					return group, nil
				default:
					t.Fatal("unsupported mutation", name)
					return nil, nil
				}
			}}
			e := c.EnsureSimulatorRackGroup(context.Background(), group)
			wantError := mode == "foreign" || mode == "changed" || mode == "bad-readback"
			if (e != nil) != wantError {
				t.Fatalf("unexpected result %v", e)
			}
			if mode == "dry-run" && calls != 0 {
				t.Fatal("dry run accessed Core")
			}
		})
	}
}

func TestExistingWorkshopSiteReadsPairingAndProfileWithoutDeploying(t *testing.T) {
	ctx := context.Background()
	r := factorytypes.SiteRequest{Name: "workshop", SiteID: "18a62620-7257-412b-b853-8081826ccc33", ExistingCoreService: "nico-api", BaseCoreNamespace: "nico-system", RESTNamespace: "nico-rest", TimeoutSeconds: 60, RackProfileID: "WORKSHOP_3_1_1_NVIDIA", RackComputeCount: 3, RackSwitchCount: 1, RackPowerShelfCount: 1}
	k := newCluster()
	agent := map[string]any{"CLUSTER_ID": r.SiteID, "CORE_GRPC_ADDRESS": "nico-api.nico-system.svc.cluster.local.:1079"}
	k.objects[objectKey("nico-rest", "configmap", "nico-rest-site-agent-config")] = map[string]any{"data": agent}
	caps := map[string]any{"compute": map[string]any{"count": 3}, "switch": map[string]any{"count": 1}, "powerShelf": map[string]any{"count": 1}}
	c := Client{Kube: k, RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
		if method != "ListRackProfiles" {
			t.Fatalf("unexpected RPC %s", method)
		}
		return map[string]any{"rackProfiles": []any{map[string]any{"rackProfileId": map[string]any{"id": r.RackProfileID}, "profile": map[string]any{"capabilities": caps}}}}, nil
	}}
	result, err := c.PrepareSite(ctx, r)
	if err != nil || result.Namespace != r.BaseCoreNamespace || result.CoreService != r.ExistingCoreService || result.FlowNamespace != "" {
		t.Fatal(result, err)
	}
	if err = c.CheckWorkshopRackProfile(ctx, r); err != nil {
		t.Fatal(err)
	}
	obj(caps["switch"])["count"] = 9
	if c.CheckWorkshopRackProfile(ctx, r) == nil {
		t.Fatal("accepted stock switch count")
	}
	agent["CORE_GRPC_ADDRESS"] = "different-core:1079"
	if _, err = c.PrepareSite(ctx, r); err == nil {
		t.Fatal("accepted unrelated Core")
	}
	if k.writes != 0 || len(k.commands) != 0 {
		t.Fatal("existing site preparation mutated the platform")
	}
}
