// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nico_lab"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_registry/types"
	"github.com/nvidia/dante/src/dante/tasks/dsx/nico_remote"
)

const (
	TaskName    = "deploy-nico-registry"
	Description = "Deploys an idempotent persistent OCI registry for NICo lab images"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoRegistry, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sshClient, closeSSH, err := nico_remote.Connect(t.workflowConf, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).DeployRegistry(nico_lab.RegistryRequest{
		Name: t.conf.Name, Image: t.conf.Image, Address: t.conf.Address,
		Port: t.conf.Port, DataVolume: t.conf.DataVolume,
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoRegistry = &types.Result{Name: result.Name, Endpoint: result.Endpoint, Created: result.Created}
	return r, nil
}
