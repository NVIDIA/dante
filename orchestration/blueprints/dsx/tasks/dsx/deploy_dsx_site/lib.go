// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_dsx_site

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	site_types "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_dsx_site/types"
)

const (
	TaskName    = "deploy-dsx-site"
	Description = "Brings up a dsx-site simulator (VM topology, BMCs, DPF DPUs, InfraSim racks) on the SSH target host"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	if err := c.Tasks.DeployDsxSite.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", TaskName, err)
	}
	return &Task{conf: c.Tasks.DeployDsxSite, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := dsx_os_sim.NewClient(sshClient, t.conf.Site)
	digest, err := client.Stage()
	if err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	if err := client.EnsureHostContainer(digest); err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	stages := t.conf.Stages
	if len(stages) == 0 {
		stages = []string{"all"}
	}
	r.DeployDsxSite = &types.Result{AssetsSHA256: digest, Stages: stages, WorkDir: t.conf.WorkDir,
		HostContainer: hostContainer(t.conf.Site)}
	log.Info("deploying dsx-site", "stages", stages, "assets_sha256", digest, "host_container", t.conf.ContainerEnabled())
	if _, err := client.Run(digest, "dsx-site.sh", nil, stages...); err != nil {
		return r, fmt.Errorf("%s stages %v: %w", TaskName, stages, err)
	}
	log.Info("dsx-site deployed", "stages", stages, "assets_sha256", digest)
	return r, nil
}

// hostContainer is the name of the host container that runs the site, or "" when the site runs on the host itself.
func hostContainer(site site_types.Site) string {
	if !site.ContainerEnabled() {
		return ""
	}
	return site.HostContainer.Name
}
