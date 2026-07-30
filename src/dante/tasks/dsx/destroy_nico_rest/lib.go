// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_rest

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nico"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_rest/types"
	"github.com/nvidia/dante/src/dante/tasks/dsx/nico_remote"
)

const (
	TaskName    = "destroy-nico-rest"
	Description = "Uninstalls the NICo REST and Temporal releases and removes their namespaces"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoRest, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = r.ConfigureNico.SourcePath
	}
	sshClient, closeSSH, err := nico_remote.Connect(t.workflowConf, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DestroyREST(nico.DestroyRESTRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, SourcePath: sourcePath,
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoRest = &types.Result{Removed: result.Removed, NamespaceRemoved: result.NamespaceRemoved}
	return r, nil
}
