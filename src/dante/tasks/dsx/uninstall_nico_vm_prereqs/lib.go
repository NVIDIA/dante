// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package uninstall_nico_vm_prereqs

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/uninstall_nico_vm_prereqs/types"
)

const (
	TaskName    = "uninstall-nico-vm-prereqs"
	Description = "Removes the vm user daemon, restores owned user lingering, removes task-specific NICo VM apt dependencies and host policy, and optionally deletes the VM workspace"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.UninstallNicoVmPrereqs, workflowConf: c}, nil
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
	result, err := nico_vm.NewClient(sshClient).Uninstall(nico_vm.UninstallRequest{
		WorkingDirectory: t.conf.WorkingDirectory, RemoveVMDir: t.conf.RemoveVMDir != nil && *t.conf.RemoveVMDir,
		RuntimeUserID: t.conf.RuntimeUserID,
		SudoPassword:  sudoPassword,
	})
	if err != nil {
		return r, err
	}
	r.UninstallNicoVmPrereqs = &types.Result{
		WorkingDirectory: result.WorkingDirectory, DaemonRemoved: result.DaemonRemoved, PackagesRemoved: result.PackagesRemoved,
		WorkspaceRemoved: result.WorkspaceRemoved,
	}
	return r, nil
}
