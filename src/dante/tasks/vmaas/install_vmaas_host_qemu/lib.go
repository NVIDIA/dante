// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_host_qemu

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	install_nico_vm_prereqs "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/install_vmaas_host_qemu/types"
)

const (
	TaskName    = "install-vmaas-host-qemu"
	Description = "Builds a pinned QEMU release with KVM nested-virtualization support into /opt/qemu-<version> (linked as /opt/qemu) on the VM host, for VMaaS labs whose tenant workers must see /dev/kvm; the distro QEMU stays untouched"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.InstallVmaasHostQemu, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	vmBinary, stateDirectory := "", ""
	var prereqs *install_nico_vm_prereqs.Result
	if r.DeployNico != nil {
		prereqs = r.DeployNico.InstallNicoVmPrereqs
	}
	if prereqs != nil && prereqs.VMBinaryPath != "" {
		vmBinary = prereqs.VMBinaryPath
		stateDirectory = prereqs.WorkingDirectory + "/state"
	} else if t.conf.WorkingDirectory != "" {
		vmBinary = t.conf.WorkingDirectory + "/bin/vm"
		stateDirectory = t.conf.WorkingDirectory + "/state"
	}
	result, err := vmaas.InstallHostQEMU(client, vmaas.HostQEMURequest{
		Version: t.conf.Version, SHA256: t.conf.SHA256, Jobs: t.conf.Jobs, SudoPassword: sudoPassword,
		FirmwareVersion: t.conf.FirmwareVersion, FirmwareSHA256: t.conf.FirmwareSHA256,
		VMBinary: vmBinary, StateDirectory: stateDirectory,
	})
	if err != nil {
		return r, err
	}
	if result.Skipped {
		log.Notice(TaskName + ": QEMU " + result.Version + " already present at " + result.Path)
	} else {
		log.Notice(TaskName + ": built QEMU " + result.Version + " at " + result.Path)
	}
	if result.DaemonRestarted {
		log.Notice(TaskName + ": vm daemon runs with " + vmaas.HostQEMUEnvironmentVariable + "=" + result.Path + " (drop-in " + result.DropIn + ")")
	} else {
		log.Notice(TaskName + ": vm daemon drop-in " + result.DropIn + " points " + vmaas.HostQEMUEnvironmentVariable + " at " + result.Path + " (guests are running; applies on the next vm-daemon restart)")
	}
	log.Notice(TaskName + ": nested-virt host firmware at " + result.Firmware)
	r.InstallVmaasHostQemu = &types.Result{Done: true, Path: result.Path, Version: result.Version, Skipped: result.Skipped, DropIn: result.DropIn, Firmware: result.Firmware, DaemonRestarted: result.DaemonRestarted}
	return r, nil
}
