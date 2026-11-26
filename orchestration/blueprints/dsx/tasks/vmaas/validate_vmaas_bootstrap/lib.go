// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_vmaas_bootstrap

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/validate_vmaas_bootstrap/types"
)

const (
	TaskName    = "validate-vmaas-bootstrap"
	Description = "Runs the post-bootstrap VMaaS check suite (Kamaji, TenantControlPlane, mirrored kubeconfig, tenant API) and fails if any check fails"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateVmaasBootstrap, workflowConf: c}, nil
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
	req := vmaas.ValidateBootstrapRequest{
		KamajiNamespace: t.conf.KamajiNamespace, TenantNamespace: t.conf.TenantNamespace, TenantName: t.conf.Name,
		TargetNamespaces: t.conf.TargetNamespaces, TargetSecretName: t.conf.TargetSecretName,
	}
	if err := vmaas.ValidateBootstrap(client, req); err != nil {
		return r, err
	}
	r.ValidateVmaasBootstrap = &types.Result{Done: true}
	return r, nil
}
