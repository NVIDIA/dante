// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package register_nico_simulator_site

import (
	"context"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/register_nico_simulator_site/types"
)

const TaskName = "register-nico-simulator-site"
const Description = "Registers an isolated simulator site through the NICo REST API"

type Task struct{ conf types.Config }

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.RegisterNicoSimulatorSite}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	if c.TimeoutSeconds <= 0 || c.TimeoutSeconds > 3600 {
		return r, fmt.Errorf("registration timeout must be between 1 and 3600 seconds")
	}
	contract, err := nico.NewClient("").LoadOpenAPIContract(c.SourcePath)
	if err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	client := nico.NewLifecycleHTTPClient(nil, false)
	session, _, err := client.OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: c.APIBaseURL, TokenURL: c.APITokenURL, ClientID: c.APIClientID, ClientSecret: c.APIClientSecret, Organization: c.Organization, OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision})
	if err != nil {
		return r, err
	}
	site, _, err := session.EnsureSimulatorSite(ctx, c.SiteName, c.DeploymentID, c.ProtectedSiteIDs)
	if err != nil {
		return r, err
	}
	r.RegisterNicoSimulatorSite = &types.Result{SiteID: site.ID, SiteName: site.Name, Status: site.Status, DeploymentID: c.DeploymentID, Planned: danteexec.DefaultExecMode == "dry-run"}
	log.Notice(fmt.Sprintf("Simulator site %s: %s (%s). Site-agent pairing is a separate step.", site.Name, site.ID, site.Status))
	return r, nil
}
