// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_vms/types"
)

const (
	TaskName    = "destroy-nico-vms"
	Description = "Removes task-created Expected Machines, stops workspace-owned DPU image builds, detaches NICo Multus networks, removes exported VM bridges, destroys the managed-host VM stack, removes its user daemon, restores owned lingering, and optionally deletes its DANTE workspace"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoVms, workflowConf: c}, nil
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
	removedExpectedMachines, err := t.cleanupExpectedMachines(sshClient, r)
	if err != nil {
		return r, err
	}
	if len(removedExpectedMachines) > 0 {
		log.Notice("Removed DANTE-owned NICo Expected Machines", "count", len(removedExpectedMachines))
	}
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_vm.NewClient(sshClient).Destroy(nico_vm.DestroyRequest{
		WorkingDirectory: t.conf.WorkingDirectory, RemoveVMDir: t.conf.RemoveVMDir != nil && *t.conf.RemoveVMDir,
		KubeconfigPath: t.conf.KubeconfigPath,
		KubectlPath:    t.conf.KubectlPath, SudoPassword: sudoPassword,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, StackRemoved: result.StackRemoved,
		NetworksDetached: result.NetworksDetached, MultusRemoved: result.MultusRemoved,
		DaemonRemoved: result.DaemonRemoved, WorkspaceRemoved: result.WorkspaceRemoved,
		ExpectedMachinesRemoved: len(removedExpectedMachines), RemovedExpectedMachineIDs: removedExpectedMachines,
	}
	return r, nil
}
