// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_nico_lab_config/types"
)

const (
	TaskName    = "prepare-nico-lab-config"
	Description = "Creates a detached NICo worktree with explicit non-HA services and isolated admin and OOB networks"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.PrepareNicoLabConfig, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).PrepareLabConfig(nico_lab.LabConfigRequest{
		SourcePath: t.conf.SourcePath, OutputPath: t.conf.OutputPath,
		ReplaceExisting: *t.conf.ReplaceExisting, SiteName: t.conf.SiteName,
		DPFEnabled:           t.conf.DPFEnabled != nil && *t.conf.DPFEnabled,
		MetalLBInternalRange: t.conf.MetalLBInternalRange, MetalLBExternalRange: t.conf.MetalLBExternalRange,
		LabAdminCIDR: t.conf.LabAdminCIDR, LabOOBCIDR: t.conf.LabOOBCIDR,
		SchedulableNodes: t.conf.SchedulableNodes, PostgresReplicas: t.conf.PostgresReplicas,
		VaultReplicas: t.conf.VaultReplicas,
	})
	if err != nil {
		return r, err
	}
	r.PrepareNicoLabConfig = &types.Result{
		DPFEnabled: result.DPFEnabled,
		SourcePath: result.SourcePath, SiteName: result.SiteName,
		MetalLBInternalRange: result.MetalLBInternalRange, MetalLBExternalRange: result.MetalLBExternalRange,
		LabAdminCIDR: result.LabAdminCIDR, LabOOBCIDR: result.LabOOBCIDR,
		SchedulableNodes: result.SchedulableNodes,
		PostgresReplicas: result.PostgresReplicas, VaultReplicas: result.VaultReplicas,
	}
	return r, nil
}
