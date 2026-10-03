// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_vmaas_vm

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/provision_vmaas_vm/types"
)

const (
	TaskName    = "provision-vmaas-vm"
	Description = "Requests one VM instance through compute-api (vm compute-form instance type, vm-profile from settings) and waits for RUNNING with the KubeVirt VirtualMachineInstance running on a tenant worker; on demand only, not part of any default workflow"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ProvisionVmaasVm, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	result, err := vmaas.ProvisionVM(client, vmaas.VMRequest{
		InstanceType: t.conf.InstanceType, VMProfile: t.conf.VMProfile,
		VMNodeType: t.conf.VMNodeType,
		OrgID:      t.conf.OrgID, UserID: t.conf.UserID, Username: t.conf.Username,
		VPCName: t.conf.VPCName, VPCID: t.conf.VPCID, SSHPublicKeyPath: t.conf.SSHPublicKeyPath,
		MaxAllocated: t.conf.MaxAllocated, TimeoutMinutes: t.conf.TimeoutMinutes,
	})
	if err != nil {
		return r, err
	}
	log.Notice(TaskName+": VM running", "instance", result.InstanceID, "vm", result.VMName, "node", result.Node, "ip", result.IP)
	r.ProvisionVmaasVm = &types.Result{Done: true, InstanceType: result.InstanceType, InstanceID: result.InstanceID, RequestID: result.RequestID, VPCID: result.VPCID, VMName: result.VMName, Node: result.Node, IP: result.IP}
	return r, nil
}
