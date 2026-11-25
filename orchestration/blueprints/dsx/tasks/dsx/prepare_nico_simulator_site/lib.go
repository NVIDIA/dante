// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package prepare_nico_simulator_site

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_nico_simulator_site/types"
)

const TaskName = "prepare-nico-simulator-site"
const Description = "Provisions a separate simulator Core, PostgreSQL, site pairing and Flow using the declared NICo platform"

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	conf := c.Tasks.PrepareNicoSimulatorSite
	conf.ChartRegistry = conf.ChartRegistry.WithDefaults(c.ChartRegistryDefaults())
	return &Task{conf, c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return r, nil
	}
	req := t.conf.SiteRequest
	if req.RMSAddress == "" && r.DeployRms != nil {
		req.RMSAddress = r.DeployRms.Endpoint
	}
	if req.SiteID == "" && r.DeployNico != nil && r.DeployNico.RegisterNicoSimulatorSite != nil {
		req.SiteID = r.DeployNico.RegisterNicoSimulatorSite.SiteID
		if req.SiteName == "" {
			req.SiteName = r.DeployNico.RegisterNicoSimulatorSite.SiteName
		}
	}
	dry := danteexec.DefaultExecMode == "dry-run"
	if e := nico_factory.ValidateSiteRequest(req, dry); e != nil {
		return r, e
	}
	client := nico_factory.Client{DryRun: dry}
	if !dry {
		ssh, closeSSH, e := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if e != nil {
			return r, e
		}
		defer closeSSH()
		client.Kube = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false).WithChartRegistry(t.conf.ChartRegistry)
	}
	result, e := client.PrepareSite(context.Background(), req)
	r.PrepareNicoSimulatorSite = &result
	return r, e
}
