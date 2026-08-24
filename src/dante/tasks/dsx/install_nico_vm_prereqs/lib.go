// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_nico_vm_prereqs

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/install_nico_vm_prereqs/types"
)

const (
	TaskName    = "install-nico-vm-prereqs"
	Description = "Installs apt-based VM host prerequisites, streams DANTE's bundled vm executable into a workspace-local directory, enables owned user lingering, starts its user daemon, and validates readiness with vm doctor"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.InstallNicoVmPrereqs, workflowConf: c}, nil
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
	result, err := nico_vm.NewClient(sshClient).Install(nico_vm.InstallRequest{
		WorkingDirectory: t.conf.WorkingDirectory, LocalVMBinaryPath: t.conf.LocalVMBinaryPath,
		RemoteVMBinaryPath: t.conf.RemoteVMBinaryPath, RemoteVMSourcePath: t.conf.RemoteVMSourcePath,
		VMBinarySHA256: t.conf.VMBinarySHA256, RuntimeUserID: t.conf.RuntimeUserID, SudoPassword: sudoPassword,
	})
	if err != nil {
		return r, err
	}
	r.InstallNicoVmPrereqs = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		VMBinarySource: result.VMBinarySource, VMBinarySHA256: result.VMBinarySHA256, VMVersion: result.VMVersion,
		RuntimeUserID: result.RuntimeUserID, DaemonInstalled: result.DaemonInstalled,
		DoctorOutput: result.DoctorOutput, Ready: result.Ready,
	}
	return r, nil
}
