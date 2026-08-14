// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/configure_nico/types"
)

const (
	TaskName    = "configure-nico"
	Description = "Discovers and validates site-specific NVIDIA Infrastructure Controller configuration"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ConfigureNico, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("configure-nico skipped")
		return r, nil
	}
	requireAll := t.conf.RequireAll == nil || *t.conf.RequireAll
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	configured, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).Configure(nico.ConfigureRequest{
		SourcePath:      t.conf.SourcePath,
		ConfigDirectory: t.conf.ConfigDirectory,
		RequireAll:      requireAll,
	})
	if err != nil {
		return r, err
	}
	r.ConfigureNico = &types.Result{
		SourcePath:    configured.SourcePath,
		Prerequisites: configured.Paths.Prerequisites,
		Core:          configured.Paths.Core,
		REST:          configured.Paths.REST,
		Flow:          configured.Paths.Flow,
		SiteAgent:     configured.Paths.SiteAgent,
		MetalLB:       configured.Paths.MetalLB,
	}
	return r, nil
}
