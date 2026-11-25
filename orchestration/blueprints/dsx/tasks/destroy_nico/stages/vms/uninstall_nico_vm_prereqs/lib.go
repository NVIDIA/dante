// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package uninstall_nico_vm_prereqs

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/uninstall_nico_vm_prereqs/types"
)

const (
	stageName = "uninstall-nico-vm-prereqs"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the uninstall-nico-vm-prereqs stage: Removes the vm user
// daemon, restores owned user lingering, removes task-specific NICo VM apt
// dependencies and host policy, and optionally deletes the VM workspace. It
// records its result on prior.UninstallNicoVmPrereqs so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.UninstallNicoVmPrereqs, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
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
		return err
	}
	prior.UninstallNicoVmPrereqs = &types.Result{
		WorkingDirectory: result.WorkingDirectory, DaemonRemoved: result.DaemonRemoved, PackagesRemoved: result.PackagesRemoved,
		WorkspaceRemoved: result.WorkspaceRemoved,
	}
	return nil
}
