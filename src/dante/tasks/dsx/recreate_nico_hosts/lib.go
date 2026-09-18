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
	types "github.com/nvidia/dante/src/dante/tasks/dsx/recreate_nico_hosts/types"
)

const (
	TaskName    = "recreate-nico-hosts"
	Description = "Recreates selected NICo managed-host guests from the current deploy-nico-vms inputs after a recreate-class host change (for example nested_virtualization); DPUs, BMCs, networks and NICo attachment stay up, the hosts re-enter NICo through PXE, and the deploy markers are refreshed"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.RecreateNicoHosts, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	deploy := t.workflowConf.Tasks.DeployNicoVms
	if deploy.DPF.Enabled != nil && *deploy.DPF.Enabled {
		return r, fmt.Errorf("%s does not support the DPF modeled topology", TaskName)
	}
	workingDirectory := t.conf.WorkingDirectory
	if workingDirectory == "" && r.DeployNicoVms != nil {
		workingDirectory = r.DeployNicoVms.WorkingDirectory
	}
	if workingDirectory == "" && r.InstallNicoVmPrereqs != nil {
		workingDirectory = r.InstallNicoVmPrereqs.WorkingDirectory
	}
	if workingDirectory == "" {
		workingDirectory = deploy.WorkingDirectory
	}
	if strings.TrimSpace(workingDirectory) == "" {
		return r, fmt.Errorf("%s requires working_directory (or a deploy-nico-vms / install-nico-vm-prereqs result)", TaskName)
	}
	machines := deploy.Machines
	if machines == 0 {
		machines = 3
	}
	sudoPassword := deploy.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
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
		return r, err
	}
	qemu := make([]types.HostQEMU, 0, len(result.QEMU))
	for _, host := range result.QEMU {
		log.Notice(TaskName+": host recreated", "host", host.Host, "machine", host.MachineType, "qemu", host.Executable)
		qemu = append(qemu, types.HostQEMU{Host: host.Host, Executable: host.Executable, MachineType: host.MachineType})
	}
	r.RecreateNicoHosts = &types.Result{Done: true, Hosts: result.Hosts, MachineType: result.MachineType, StackPath: result.StackPath, QEMU: qemu}
	return r, nil
}
