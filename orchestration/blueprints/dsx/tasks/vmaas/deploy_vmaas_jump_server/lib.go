// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_vmaas_jump_server

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/deploy_vmaas_jump_server/types"
)

const (
	TaskName    = "deploy-vmaas-jump-server"
	Description = "Deploys the tenant jump server (kubectl + k9s against the tenant control plane) into the tenant namespace, as dsx-sbom's bootstrap chart does"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployVmaasJumpServer, workflowConf: c}, nil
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
	req := vmaas.JumpServerRequest{
		Image: t.conf.Image, PullSecretName: t.conf.PullSecretName, TenantNamespace: t.conf.TenantNamespace, TenantName: t.conf.Name, TimeoutSeconds: t.conf.TimeoutSeconds}
	if err := vmaas.DeployJumpServer(client, req); err != nil {
		return r, err
	}
	r.DeployVmaasJumpServer = &types.Result{Done: true, TenantNamespace: t.conf.TenantNamespace}
	return r, nil
}
