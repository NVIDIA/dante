// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package checkout_nico_source

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/checkout_nico_source/types"
)

const (
	TaskName    = "checkout-nico-source"
	Description = "Clones or updates a pinned unified NICo source checkout"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.CheckoutNicoSource, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).CheckoutSource(nico_lab.SourceCheckoutRequest{
		Repository: t.conf.Repository, Revision: t.conf.Revision, SourcePath: t.conf.SourcePath,
		Update:            t.conf.Update == nil || *t.conf.Update,
		IncludeSubmodules: t.conf.IncludeSubmodules == nil || *t.conf.IncludeSubmodules,
	})
	if err != nil {
		return r, err
	}
	r.CheckoutNicoSource = &types.Result{
		Repository: result.Repository, Revision: result.Revision, SourcePath: result.SourcePath,
	}
	return r, nil
}
