// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package mirror_vmaas_tenant_kubeconfig

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/mirror_vmaas_tenant_kubeconfig/types"
)

const (
	TaskName    = "mirror-vmaas-tenant-kubeconfig"
	Description = "Copies the tenant admin kubeconfig Secret into the namespaces whose services mount it"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.MirrorVmaasTenantKubeconfig, workflowConf: c}, nil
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
	req := vmaas.MirrorRequest{
		SourceNamespace: t.conf.TenantNamespace, TenantName: t.conf.Name,
		TargetNamespaces: t.conf.TargetNamespaces, TargetSecretName: t.conf.TargetSecretName,
	}
	if err := vmaas.MirrorTenantKubeconfig(client, req); err != nil {
		return r, err
	}
	r.MirrorVmaasTenantKubeconfig = &types.Result{Done: true, TargetNamespaces: t.conf.TargetNamespaces, TargetSecretName: t.conf.TargetSecretName}
	return r, nil
}
