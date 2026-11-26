// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_vmaas_tenant_resources

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/apply_vmaas_tenant_resources/types"
)

const (
	TaskName    = "apply-vmaas-tenant-resources"
	Description = "Creates the VMaaS tenant bootstrap namespace and its NGC pull secret"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ApplyVmaasTenantResources, workflowConf: c}, nil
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
	req := vmaas.TenantResourcesRequest{
		Namespace: t.conf.TenantNamespace, PullSecretName: t.conf.PullSecretName, NGCAPIKey: t.conf.NGCLaunchlayerAPIKey,
	}
	if err := vmaas.ApplyTenantResources(client, req); err != nil {
		return r, err
	}
	r.ApplyVmaasTenantResources = &types.Result{Done: true, TenantNamespace: t.conf.TenantNamespace, PullSecretName: t.conf.PullSecretName}
	return r, nil
}
