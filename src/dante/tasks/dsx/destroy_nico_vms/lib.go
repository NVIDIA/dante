// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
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
	dpf := t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled
	if dpf && t.conf.RemoveVMDir != nil && *t.conf.RemoveVMDir {
		return r, fmt.Errorf("DPF cleanup retains build inputs; use uninstall-nico-vm-prereqs with remove_vm_dir after destroying the DPF stack")
	}
	if !dpf && r.DeployNicoVms != nil && r.DeployNicoVms.DPFEnabled {
		return r, fmt.Errorf("destroy-nico-vms must set dpf.enabled for a DPF deployment")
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
	if dpf {
		working := t.conf.WorkingDirectory
		if working == "" && r.DeployNicoVms != nil {
			working = r.DeployNicoVms.WorkingDirectory
		}
		if working == "" && r.PrepareNicoDpf != nil {
			working = r.PrepareNicoDpf.WorkingDirectory
		}
		if err := nico_dpf.NewClient(sshClient).Phase(working, "destroy"); err != nil {
			return r, err
		}
		r.DestroyNicoVms = &types.Result{WorkingDirectory: working, StackRemoved: true, NetworksDetached: true, MultusRemoved: true,
			ExpectedMachinesRemoved: len(removedExpectedMachines), RemovedExpectedMachineIDs: removedExpectedMachines}
		return r, nil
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
