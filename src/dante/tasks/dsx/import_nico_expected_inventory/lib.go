// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package import_nico_expected_inventory

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/import_nico_expected_inventory/types"
	"path/filepath"
	"time"
)

const TaskName = "import-nico-expected-inventory"
const Description = "Imports observed simulator inventory through the site-scoped NICo Expected Resource APIs"

type Task struct {
	conf      types.Config
	workspace string
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ImportNicoExpectedInventory, workspace: c.Global.WorkspaceDir}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	if c.Concurrency < 1 || c.Concurrency > 32 || c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 600 {
		return r, fmt.Errorf("concurrency must be 1 to 32 and request timeout 1 to 600 seconds")
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 7200 {
		return r, fmt.Errorf("import timeout must be between 1 and 7200 seconds")
	}
	siteID := c.SiteID
	if siteID == "" && r.RegisterNicoSimulatorSite != nil {
		siteID = r.RegisterNicoSimulatorSite.SiteID
	}
	name := c.InventoryFile
	if name == "" && r.PrepareNicoSimulatorInventory != nil {
		name = r.PrepareNicoSimulatorInventory.InventoryFile
	}
	if name == "" {
		return r, fmt.Errorf("inventory_file is required")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(t.workspace, name)
	}
	records, err := nico.ReadExpectedInventory(name)
	if err != nil {
		return r, err
	}
	contract, err := nico.NewClient("").LoadOpenAPIContract(c.SourcePath)
	if err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	session, _, err := nico.NewLifecycleHTTPClientWithTimeout(nil, false, time.Duration(c.RequestTimeoutSeconds)*time.Second).OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: c.APIBaseURL, TokenURL: c.APITokenURL, ClientID: c.APIClientID, ClientSecret: c.APIClientSecret, Organization: c.Organization, OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision})
	if err != nil {
		return r, err
	}
	results, _, err := session.ReconcileExpectedInventory(ctx, siteID, c.ProtectedSiteIDs, records, nico.ExpectedInventoryOptions{Concurrency: c.Concurrency, MachineBatchSize: c.MachineBatchSize})
	result := &types.Result{SiteID: siteID, Completed: len(results), Total: len(records), Actions: map[string]int{}, Planned: danteexec.DefaultExecMode == "dry-run"}
	for _, v := range results {
		result.Actions[string(v.Action)]++
	}
	r.ImportNicoExpectedInventory = result
	if err != nil {
		return r, fmt.Errorf("inventory import stopped after %d of %d records; rerun to reconcile current state: %w", len(results), len(records), err)
	}
	log.Notice(fmt.Sprintf("Expected inventory verified: %d records in site %s", len(results), siteID))
	return r, nil
}
