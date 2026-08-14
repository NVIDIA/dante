// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_microk8s

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_microk8s/types"
)

const (
	TaskName    = "destroy-nico-microk8s"
	Description = "Resets the Dante-owned remote MicroK8s cluster and optionally removes its snap"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoMicrok8s, workflowConf: c}, nil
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).DestroyMicrok8s(nico_lab.DestroyMicrok8sRequest{
		SudoPassword: sudoPassword,
		Confirm:      t.conf.Confirm != nil && *t.conf.Confirm,
		Reset:        t.conf.Reset != nil && *t.conf.Reset,
		RemoveSnap:   t.conf.RemoveSnap != nil && *t.conf.RemoveSnap,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoMicrok8s = &types.Result{Reset: result.Reset, SnapRemoved: result.SnapRemoved}
	return r, nil
}
