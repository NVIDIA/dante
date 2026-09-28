// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recreate_nico_hosts

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	deploy_nico_vms "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/recreate_nico_hosts/types"
)

const (
	stageName = "recreate-nico-hosts"
)

type stage struct {
	conf         types.Config
	deployVMs    deploy_nico_vms.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the recreate-nico-hosts stage: Recreates selected NICo managed-
// host guests from the current deploy-nico-vms inputs after a recreate-class
// host change (for example nested_virtualization); DPUs, BMCs, networks and
// NICo attachment stay up, the hosts re-enter NICo through PXE, and the deploy
// markers are refreshed. It records its result on prior.RecreateNicoHosts so
// later stages can consume it, and also returns it.
//
// The machine count, force injection, nested virtualization, images, and sudo
// password come from deployVMs, the deploy-nico-vms configuration the
// orchestrator passes in, so both stages render the same manifest.
func Run(w tasks.WorkflowConfig, conf types.Config, deployVMs deploy_nico_vms.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, deployVMs: deployVMs, workflowConf: w}.run(prior)
	return prior.RecreateNicoHosts, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	deploy := t.deployVMs
	if deploy.DPF.Enabled != nil && *deploy.DPF.Enabled {
		return fmt.Errorf("%s does not support the DPF modeled topology", stageName)
	}
	workingDirectory := t.conf.WorkingDirectory
	if workingDirectory == "" && prior.DeployNicoVms != nil {
		workingDirectory = prior.DeployNicoVms.WorkingDirectory
	}
	if workingDirectory == "" && prior.InstallNicoVmPrereqs != nil {
		workingDirectory = prior.InstallNicoVmPrereqs.WorkingDirectory
	}
	if workingDirectory == "" {
		workingDirectory = deploy.WorkingDirectory
	}
	if strings.TrimSpace(workingDirectory) == "" {
		return fmt.Errorf("%s requires working_directory (or a deploy-nico-vms / install-nico-vm-prereqs result)", stageName)
	}
	machines := deploy.Machines
	if machines == 0 {
		machines = 3
	}
	sudoPassword := deploy.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_vm.NewClient(sshClient).RecreateHosts(nico_vm.RecreateHostsRequest{
		WorkingDirectory: workingDirectory, HostNumbers: t.conf.HostNumbers,
		Machines: machines, ForceInject: deploy.ForceInject,
		NestedVirtualization: deploy.NestedVirtualization != nil && *deploy.NestedVirtualization,
		BMCImage:             deploy.BMCImage, DPUAgentImage: deploy.DPUAgentImage, DHCPServerImage: deploy.DHCPServerImage,
		SudoPassword: sudoPassword,
	})
	if err != nil {
		return err
	}
	qemu := make([]types.HostQEMU, 0, len(result.QEMU))
	for _, host := range result.QEMU {
		log.Notice(stageName+": host recreated", "host", host.Host, "machine", host.MachineType, "qemu", host.Executable)
		qemu = append(qemu, types.HostQEMU{Host: host.Host, Executable: host.Executable, MachineType: host.MachineType})
	}
	prior.RecreateNicoHosts = &types.Result{Done: true, Hosts: result.Hosts, MachineType: result.MachineType, StackPath: result.StackPath, QEMU: qemu}
	return nil
}
