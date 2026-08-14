// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_registry/types"
)

const (
	TaskName    = "destroy-nico-registry"
	Description = "Removes the explicitly named remote NICo registry container and optional data volume"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoRegistry, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).DestroyRegistry(nico_lab.DestroyRegistryRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, Name: t.conf.Name,
		DataVolume: t.conf.DataVolume, RemoveDataVolume: t.conf.RemoveDataVolume != nil && *t.conf.RemoveDataVolume,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoRegistry = &types.Result{
		Name: result.Name, Removed: result.Removed, DataVolume: result.DataVolume,
		DataVolumeRemoved: result.DataVolumeRemoved,
	}
	return r, nil
}
