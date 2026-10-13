// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_launch_layer_tenant

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/create_launch_layer_tenant/types"
)

const (
	TaskName    = "create-launch-layer-tenant"
	Description = "Creates the LaunchLayer tenant (tenant-mgmt org) that owns instance requests; tenant-mgmt starts empty and compute-api refuses requests from an unknown org"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.CreateLaunchLayerTenant, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	orgID := t.conf.OrgID
	if orgID == "" {
		orgID = launchlayer.DefaultTenantOrgID
	}
	if err := launchlayer.EnsureTenant(client, launchlayer.TenantRequest{OrgID: orgID, OrgName: t.conf.OrgName, CSCNamespace: t.conf.CSCNamespace}); err != nil {
		return r, err
	}
	r.CreateLaunchLayerTenant = &types.Result{Done: true, OrgID: orgID}
	return r, nil
}
