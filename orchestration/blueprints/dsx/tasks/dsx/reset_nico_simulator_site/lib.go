// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package reset_nico_simulator_site

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/reset_nico_simulator_site/types"
	"net/http"
	"net/url"
	"time"
)

const TaskName = "reset-nico-simulator-site"
const Description = "Retires an owned simulator site through NICo and removes its dedicated Core, Flow and PostgreSQL state after tenant cleanup"

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{c.Tasks.ResetNicoSimulatorSite, c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	if c.Confirm == nil || !*c.Confirm {
		return r, fmt.Errorf("reset requires confirm: true for the exact site UUID")
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 3600 {
		return r, fmt.Errorf("reset deadline must be 1 to 3600 seconds")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	dry := danteexec.DefaultExecMode == "dry-run"
	client := nico_factory.Client{DryRun: dry}
	retirement := nico_factory.SiteRetirement{FleetName: c.FleetName, RMSNamespace: c.RMSNamespace, SimulatorNamespace: c.SimulatorNamespace, SimulatorName: c.SimulatorName, Name: c.Name, SiteID: c.SiteID, DatabaseNamespace: c.DatabaseNamespace, ProtectedNamespaces: c.ProtectedNamespaces}
	if !dry {
		ssh, closeSSH, err := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if err != nil {
			return r, err
		}
		defer closeSSH()
		client.Kube = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false)
	}
	retirement, err := client.ResolveSiteRetirement(ctx, retirement)
	if err != nil {
		return r, err
	}
	c.SiteID = retirement.SiteID
	if err := client.CheckSiteRetirement(ctx, retirement); err != nil {
		return r, err
	}
	contract, err := nico.NewClient("").LoadOpenAPIContract(c.SourcePath)
	if err != nil {
		return r, err
	}
	session, _, err := nico.NewLifecycleHTTPClient(nil, false).OpenInventoryFlow(ctx, nico.MachineFlowRequest{BaseURL: c.APIBaseURL, TokenURL: c.APITokenURL, ClientID: c.APIClientID, ClientSecret: c.APIClientSecret, Organization: c.Organization, OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision})
	if err != nil {
		return r, err
	}
	observed, err := session.DoJSON(ctx, "observe-reset-site", http.MethodGet, "/site/"+url.PathEscape(c.SiteID), "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK, http.StatusNotFound}, nil)
	if err != nil {
		return r, err
	}
	if dry || observed.StatusCode != http.StatusNotFound {
		if c.CleanupWorkshopResources != nil && *c.CleanupWorkshopResources {
			if _, err = session.CleanupSimulatorWorkshop(ctx, c.SiteID, c.SiteName, c.DeploymentID, c.ProtectedSiteIDs); err != nil {
				return r, err
			}
		}
		if _, err = session.RetireSimulatorSite(ctx, c.SiteID, c.SiteName, c.DeploymentID, c.ProtectedSiteIDs); err != nil {
			return r, err
		}
	}
	result := &types.Result{SiteID: c.SiteID, Planned: dry}
	r.ResetNicoSimulatorSite = result
	if dry {
		return r, nil
	}
	// Read observations until the accepted cascade has actually removed the
	// registration and its inventory. No deletion request is automatically retried.
	for {
		complete := true
		op, err := session.DoJSON(ctx, "observe-retired-site", http.MethodGet, "/site/"+url.PathEscape(c.SiteID), "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK, http.StatusNotFound}, nil)
		if err != nil {
			return r, err
		}
		complete = op.StatusCode == http.StatusNotFound
		for _, resource := range []string{"machine", "expected-machine", "expected-switch", "expected-power-shelf", "expected-rack", "instance/type", "vpc", "ipblock"} {
			empty, err := session.SiteCollectionEmpty(ctx, resource, c.SiteID)
			if err != nil {
				return r, err
			}
			complete = complete && empty
		}
		if complete {
			break
		}
		select {
		case <-ctx.Done():
			return r, fmt.Errorf("site cleanup not terminal: %w", ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
	if err = client.RetireSiteInfrastructure(ctx, retirement); err != nil {
		return r, err
	}
	result.Retired = true
	return r, nil
}
