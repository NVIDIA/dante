// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_openapi

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nico"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_openapi/types"
	"github.com/nvidia/dante/src/dante/tasks/dsx/nico_remote"
)

const (
	TaskName    = "destroy-nico-openapi"
	Description = "Removes the DANTE-owned NICo Swagger UI container and staged browser-mock assets"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoOpenapi, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if t.conf.Confirm == nil || !*t.conf.Confirm {
		return r, fmt.Errorf("%s requires confirm: true", TaskName)
	}
	sshClient, closeSSH, err := nico_remote.Connect(t.workflowConf, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	removed, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DestroyOpenAPI(t.conf.ContainerName)
	if err != nil {
		return r, err
	}
	r.DestroyNicoOpenapi = &types.Result{ContainerName: t.conf.ContainerName, Removed: removed}
	return r, nil
}
