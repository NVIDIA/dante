// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deprovision_vmaas_tenant_workers

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/deprovision_vmaas_tenant_workers/types"
)

const (
	TaskName    = "deprovision-vmaas-tenant-workers"
	Description = "Deletes the tenant workers through compute-api and waits for TERMINATED, the tenant Nodes to disappear and the hosts to be available again"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeprovisionVmaasTenantWorkers, workflowConf: c}, nil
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
	req := vmaas.DeprovisionRequest{
		InstanceTypes: t.conf.InstanceTypes, OrgID: t.conf.OrgID,
		CSCNamespace: t.conf.CSCNamespace, DHNamespace: t.conf.DHNamespace, TimeoutMinutes: t.conf.TimeoutMinutes,
	}
	if err := vmaas.DeprovisionTenantWorkers(client, req); err != nil {
		return r, err
	}
	r.DeprovisionVmaasTenantWorkers = &types.Result{Done: true}
	return r, nil
}
