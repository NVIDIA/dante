// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package import_nico_expected_inventory

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory/types"
)

type stage struct {
	conf      types.Config
	workspace string
}

// Run executes the import-nico-expected-inventory stage: Imports observed
// simulator inventory through the site-scoped NICo Expected Resource APIs. It
// records its result on prior.ImportNicoExpectedInventory so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workspace: w.Global.WorkspaceDir}.run(prior)
	return prior.ImportNicoExpectedInventory, err
}

func (t stage) run(prior *stages.Results) error {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return nil
	}
	if c.Concurrency < 1 || c.Concurrency > 32 || c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 600 {
		return fmt.Errorf("concurrency must be 1 to 32 and request timeout 1 to 600 seconds")
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 7200 {
		return fmt.Errorf("import timeout must be between 1 and 7200 seconds")
	}
	siteID := c.SiteID
	if siteID == "" && prior.RegisterNicoSimulatorSite != nil {
		siteID = prior.RegisterNicoSimulatorSite.SiteID
	}
	name := c.InventoryFile
	if name == "" && prior.Workflow.SetEquipmentInventory != nil {
		name = prior.Workflow.SetEquipmentInventory.InventoryFile
	}
	if name == "" {
		return fmt.Errorf("inventory_file is required")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(t.workspace, name)
	}
	records, err := nico.ReadExpectedInventory(name)
	if err != nil {
		return err
	}
	records, err = selectResourceKinds(records, c.ResourceKinds)
	if err != nil {
		return err
	}
	contract, err := nico.NewClient("").LoadOpenAPIContract(c.SourcePath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	session, _, err := nico.NewLifecycleHTTPClientWithTimeout(nil, false, time.Duration(c.RequestTimeoutSeconds)*time.Second).OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: c.APIBaseURL, TokenURL: c.APITokenURL, ClientID: c.APIClientID, ClientSecret: c.APIClientSecret, Organization: c.Organization, OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision})
	if err != nil {
		return err
	}
	if err := session.WaitSiteRegistered(ctx, siteID, c.ProtectedSiteIDs); err != nil {
		return err
	}
	results, _, err := session.ReconcileExpectedInventory(ctx, siteID, c.ProtectedSiteIDs, records, nico.ExpectedInventoryOptions{Concurrency: c.Concurrency, MachineBatchSize: c.MachineBatchSize})
	result := &types.Result{SiteID: siteID, Completed: len(results), Total: len(records), Actions: map[string]int{}, Planned: danteexec.DefaultExecMode == "dry-run"}
	for _, v := range results {
		result.Actions[string(v.Action)]++
	}
	prior.ImportNicoExpectedInventory = result
	if err != nil {
		return fmt.Errorf("inventory import stopped after %d of %d records; rerun to reconcile current state: %w", len(results), len(records), err)
	}
	log.Notice(fmt.Sprintf("Expected inventory verified: %d records in site %s", len(results), siteID))
	return nil
}

func selectResourceKinds(records []nico.ExpectedResourceSpec, kinds []string) ([]nico.ExpectedResourceSpec, error) {
	if len(kinds) == 0 {
		return records, nil
	}
	selected := map[nico.ExpectedResourceKind]bool{}
	for _, raw := range kinds {
		kind := nico.ExpectedResourceKind(raw)
		switch kind {
		case nico.ExpectedRackResource, nico.ExpectedMachineResource, nico.ExpectedSwitchResource, nico.ExpectedPowerShelfResource:
		default:
			return nil, fmt.Errorf("unsupported Expected resource kind %q", raw)
		}
		if selected[kind] {
			return nil, fmt.Errorf("duplicate Expected resource kind %q", raw)
		}
		selected[kind] = true
	}
	out := []nico.ExpectedResourceSpec{}
	for _, record := range records {
		if selected[record.Kind] {
			out = append(out, record)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no inventory records match resource_kinds")
	}
	return out, nil
}
