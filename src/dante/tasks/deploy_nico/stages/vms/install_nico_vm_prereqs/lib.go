// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_nico_vm_prereqs

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
)

const (
	stageName = "install-nico-vm-prereqs"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the install-nico-vm-prereqs stage: Installs apt-based VM host
// prerequisites, streams DANTE's bundled vm executable into a workspace-local
// directory, enables owned user lingering, starts its user daemon, and
// validates readiness with vm doctor. It records its result on
// prior.InstallNicoVmPrereqs so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.InstallNicoVmPrereqs, err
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
	result, err := nico_vm.NewClient(sshClient).Install(nico_vm.InstallRequest{
		ImageRegistry:    t.workflowConf.ImageRegistryDefaults(),
		WorkingDirectory: t.conf.WorkingDirectory, LocalVMBinaryPath: t.conf.LocalVMBinaryPath,
		RemoteVMBinaryPath: t.conf.RemoteVMBinaryPath, RemoteVMSourcePath: t.conf.RemoteVMSourcePath,
		VMBinarySHA256: t.conf.VMBinarySHA256, RuntimeUserID: t.conf.RuntimeUserID, SudoPassword: sudoPassword,
	})
	if err != nil {
		return err
	}
	prior.InstallNicoVmPrereqs = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		VMBinarySource: result.VMBinarySource, VMBinarySHA256: result.VMBinarySHA256, VMVersion: result.VMVersion,
		RuntimeUserID: result.RuntimeUserID, DaemonInstalled: result.DaemonInstalled,
		DoctorOutput: result.DoctorOutput, Ready: result.Ready,
	}
	return nil
}
