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
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/register_nico_simulator_site/types"
)

type stage struct{ conf types.Config }

// Run executes the register-nico-simulator-site stage: Registers an isolated
// simulator site through the NICo REST API. It records its result on
// prior.RegisterNicoSimulatorSite so later stages can consume it, and also
// returns it.
func Run(_ tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf}.run(prior)
	return prior.RegisterNicoSimulatorSite, err
}

func (t stage) run(prior *stages.Results) error {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return nil
	}
	if c.TimeoutSeconds <= 0 || c.TimeoutSeconds > 3600 {
		return fmt.Errorf("registration timeout must be between 1 and 3600 seconds")
	}
	contract, err := nico.NewClient("").LoadOpenAPIContract(c.SourcePath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	client := nico.NewLifecycleHTTPClient(nil, false)
	session, _, err := client.OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: c.APIBaseURL, TokenURL: c.APITokenURL, ClientID: c.APIClientID, ClientSecret: c.APIClientSecret, Organization: c.Organization, OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision})
	if err != nil {
		return err
	}
	site, _, err := session.EnsureSimulatorSite(ctx, c.SiteName, c.DeploymentID, c.ProtectedSiteIDs)
	if err != nil {
		return err
	}
	if c.EnableFlowCapability != nil && *c.EnableFlowCapability {
		if _, err = session.EnableSimulatorFlow(ctx, site.ID, c.SiteName, c.DeploymentID); err != nil {
			return err
		}
	}
	prior.RegisterNicoSimulatorSite = &types.Result{SiteID: site.ID, SiteName: site.Name, Status: site.Status, DeploymentID: c.DeploymentID, Planned: danteexec.DefaultExecMode == "dry-run"}
	log.Notice(fmt.Sprintf("Simulator site %s: %s (%s). Site-agent pairing is a separate step.", site.Name, site.ID, site.Status))
	return nil
}
