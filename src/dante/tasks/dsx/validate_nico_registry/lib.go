// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nico_lab"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/nico_remote"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_registry/types"
)

const (
	TaskName    = "validate-nico-registry"
	Description = "Validates registry reachability and the requested NICo image manifests"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNicoRegistry, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).ValidateRegistry(nico_lab.RegistryValidationRequest{
		Endpoint: t.conf.Endpoint, Scheme: t.conf.Scheme, Images: t.conf.Images, Tag: t.conf.Tag,
	})
	if err != nil {
		return r, err
	}
	r.ValidateNicoRegistry = &types.Result{Endpoint: result.Endpoint, Reachable: result.Reachable, VerifiedImages: result.VerifiedImages}
	return r, nil
}
