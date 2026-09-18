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
	request := nico_lab.LabConfigRequest{
		RMSAPIURL: t.conf.RMS.APIURL, RMSEnforceTLS: t.conf.RMS.EnforceTLS == nil || *t.conf.RMS.EnforceTLS,
		SourcePath: t.conf.SourcePath, OutputPath: t.conf.OutputPath,
		ReplaceExisting: *t.conf.ReplaceExisting, SiteName: t.conf.SiteName,
		DPFEnabled:           t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled,
		MetalLBInternalRange: t.conf.MetalLBInternalRange, MetalLBExternalRange: t.conf.MetalLBExternalRange,
		LabAdminCIDR: t.conf.LabAdminCIDR, LabOOBCIDR: t.conf.LabOOBCIDR,
		SchedulableNodes: t.conf.SchedulableNodes, PostgresReplicas: t.conf.PostgresReplicas,
		VaultReplicas: t.conf.VaultReplicas,
	}
	if err := applyDPFArtifactDefaults(&request, t.conf.DPF, r); err != nil {
		return r, err
	}
	result, err := nico_lab.NewClient(sshClient).PrepareLabConfig(request)
	if err != nil {
		return r, err
	}
	r.PrepareNicoLabConfig = &types.Result{
		RMSAPIURL: result.RMSAPIURL, RMSEnforceTLS: result.RMSEnforceTLS,
		DPFEnabled: result.DPFEnabled,
		SourcePath: result.SourcePath, SiteName: result.SiteName,
		MetalLBInternalRange: result.MetalLBInternalRange, MetalLBExternalRange: result.MetalLBExternalRange,
		LabAdminCIDR: result.LabAdminCIDR, LabOOBCIDR: result.LabOOBCIDR,
		SchedulableNodes: result.SchedulableNodes,
		PostgresReplicas: result.PostgresReplicas, VaultReplicas: result.VaultReplicas,
	}
	return r, nil
}
