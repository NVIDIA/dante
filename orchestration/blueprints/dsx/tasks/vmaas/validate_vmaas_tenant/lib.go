// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_vmaas_tenant

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/validate_vmaas_tenant/types"
)

const (
	TaskName    = "validate-vmaas-tenant"
	Description = "Runs the VMaaS tenant-cluster check suite (nodes Ready, cluster-node instances RUNNING, SDN and control-plane addons available) and fails if any check fails"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateVmaasTenant, workflowConf: c}, nil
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
	if err := vmaas.ValidateTenant(client, vmaas.ValidateTenantRequest{
		DHNamespace: t.conf.DHNamespace, MinNodes: t.conf.MinNodes, WaitSeconds: t.conf.WaitSeconds,
		VMNodeType:           t.conf.VMNodeType,
		ExpectVirtualization: t.conf.ExpectVirtualization == nil || *t.conf.ExpectVirtualization,
		SkipGPUOperator:      t.conf.SkipGPUOperator != nil && *t.conf.SkipGPUOperator,
		SkipKyverno:          t.conf.SkipKyverno != nil && *t.conf.SkipKyverno,
	}); err != nil {
		return r, err
	}
	r.ValidateVmaasTenant = &types.Result{Done: true}
	return r, nil
}
