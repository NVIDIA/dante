// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_mirage

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage"
	target "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	nicostages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	importstage "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/import_nico_expected_inventory"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_mirage/stages"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_mirage/types"
	"golang.org/x/sync/errgroup"
	"time"
)

const TaskName = "deploy-mirage"
const Description = "Prepares a NICo site, deploys Mirage and enrolls its StratumSIM fleet"

type Task struct{ workflow tasks.WorkflowConfig }

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) { return &Task{c}, nil }
func (t Task) GetName() string                            { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.workflow.Tasks.DeployMirage
	if c.Skip != nil && *c.Skip {
		return results, nil
	}
	attach := c.Fleet.Skip == nil || !*c.Fleet.Skip
	if c.Site.Skip != nil && *c.Site.Skip {
		return results, fmt.Errorf("deploy-mirage requires the site stage")
	}
	if attach && (results.DeployStratumSim == nil || c.Fleet.MirageImage == "") {
		return results, fmt.Errorf("deploy-mirage requires deploy-stratum-sim and fleet.mirage_image")
	}
	if err := mirage.ValidateRouter(c.Fleet.Name, c.Router); err != nil {
		return results, err
	}
	if c.Router.Name != "" && !attach {
		return results, fmt.Errorf("configured router requires fleet enrollment")
	}
	prepared, err := stages.NewSite(c.Site, t.workflow).Prepare(results)
	result := &types.Result{Site: prepared, Router: c.Router}
	results.DeployMirage = result
	if err != nil {
		return results, err
	}
	if c.Inventory.InventoryFile != "" || c.Inventory.APIBaseURL != "" {
		if c.Inventory.SiteID != "" && c.Inventory.SiteID != prepared.SiteID {
			return results, fmt.Errorf("inventory targets another NICo site")
		}
		c.Inventory.SiteID = prepared.SiteID
		result.Inventory, err = importstage.Run(t.workflow, c.Inventory, &nicostages.Results{Workflow: results})
		if err != nil {
			return results, err
		}
	}
	if !attach {
		return results, nil
	}
	s := result.Site
	f := c.Fleet
	if (f.SiteID != "" && f.SiteID != s.SiteID) || (f.Namespace != "" && f.Namespace != s.Namespace) || (f.CoreService != "" && f.CoreService != s.CoreService) || (f.SharedSiteAgentNamespace != "" && f.SharedSiteAgentNamespace != s.SharedSiteAgentNamespace) {
		return results, fmt.Errorf("fleet settings conflict with prepared NICo site")
	}
	agent := s.SharedSiteAgentNamespace
	if agent == "" {
		agent = s.Namespace
	}
	dep := f.CoreDeployment
	if dep == "" {
		dep = s.CoreService
	}
	cm := f.SiteAgentConfigMap
	if cm == "" {
		cm = "nico-rest-site-agent-config"
	}
	rms := f.RMSNamespace
	if rms == "" && results.DeployRms != nil {
		rms = results.DeployRms.Namespace
	}
	result.Target = target.Target{Name: f.Name, SiteID: s.SiteID, Namespace: s.Namespace, CoreDeployment: dep, CoreService: s.CoreService, RMSNamespace: rms, SimulatorNamespace: results.DeployStratumSim.Namespace, SimulatorName: results.DeployStratumSim.Name, AgentNamespace: agent, AgentConfigMap: cm}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(f.TimeoutSeconds)*time.Second)
	defer cancel()
	connector := stages.NewFleet(f, t.workflow)
	hasTenant := c.TenantEndpoint != (target.TenantEndpoint{})
	hasRegistry := c.ChartRegistry != (target.ChartRegistry{})
	bootstrapCredential := c.InitializeSiteCredential != nil && *c.InitializeSiteCredential
	if c.Router.Name == "" && !hasTenant && !hasRegistry && !bootstrapCredential {
		result.Fleet, err = connector.Connect(ctx, results, prepared)
		return results, err
	}
	router := mirage.RouterClient{DryRun: danteexec.DefaultExecMode == "dry-run"}
	tenant := mirage.Client{DryRun: router.DryRun}
	if !router.DryRun {
		client, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if e != nil {
			return results, e
		}
		defer closeSSH()
		router.SSH = client
		tenant.Kube = kube.NewRemote(client, t.workflow.GetKubeConfig(results), false)
	}
	// These prerequisites own separate resources. Complete all of them before
	// admitting the fleet or attaching worker interfaces.
	setup, setupCtx := errgroup.WithContext(ctx)
	if bootstrapCredential {
		setup.Go(func() error {
			return tenant.EnsureSiteCredentials(setupCtx, f.VaultTokenNamespace, f.VaultTokenSecret, f.VaultNamespace, f.VaultPod, result.Target.SimulatorNamespace, result.Target.SimulatorName)
		})
	}
	if hasRegistry {
		image := f.NetworkImage
		if image == "" && results.DeployNico != nil && results.DeployNico.BuildNicoSimulatorImages != nil {
			image = results.DeployNico.BuildNicoSimulatorImages.NetworkImage
		}
		charts := mirage.ChartClient{SSH: router.SSH, Kubeconfig: t.workflow.GetKubeConfig(results), DryRun: router.DryRun}
		setup.Go(func() error {
			err := charts.Configure(setupCtx, f.Name, image, c.ChartRegistry)
			if err == nil {
				result.ChartNamespace = c.ChartRegistry.Namespace
			}
			return err
		})
	}
	if hasTenant {
		setup.Go(func() error { return tenant.PrepareTenant(setupCtx, c.TenantEndpoint) })
	}
	if c.Router.Name != "" {
		setup.Go(func() error { return router.Prepare(setupCtx, f.Name, c.Router) })
	}
	if err := setup.Wait(); err != nil {
		return results, err
	}
	if c.Router.Name == "" {
		result.Fleet, err = connector.Connect(ctx, results, prepared)
		return results, err
	}
	group, gctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		e := router.WaitReady(gctx, f.Name, c.Router)
		result.RouterReady = e == nil && !router.DryRun
		return e
	})
	group.Go(func() error { v, e := connector.Connect(gctx, results, prepared); result.Fleet = v; return e })
	return results, group.Wait()
}
