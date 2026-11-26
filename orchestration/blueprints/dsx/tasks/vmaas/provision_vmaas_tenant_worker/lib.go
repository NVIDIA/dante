// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_vmaas_tenant_worker

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/provision_vmaas_tenant_worker/types"
)

const (
	TaskName    = "provision-vmaas-tenant-worker"
	Description = "Requests one cluster-node instance per configured instance type (cpu worker, gpu VM-capacity worker) through compute-api and waits until LaunchLayer reports each RUNNING and the tenant cluster reports the node Ready"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ProvisionVmaasTenantWorker, workflowConf: c}, nil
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
	req := vmaas.WorkerRequest{
		InstanceTypes: t.conf.InstanceTypes, InstanceType: t.conf.InstanceType, HostOSProfile: t.conf.HostOSProfile,
		OrgID: t.conf.OrgID, UserID: t.conf.UserID, Username: t.conf.Username,
		VPCID: t.conf.VPCID, VPCName: t.conf.VPCName, SSHPublicKeyPath: t.conf.SSHPublicKeyPath,
		CSCNamespace: t.conf.CSCNamespace, DHNamespace: t.conf.DHNamespace, TimeoutMinutes: t.conf.TimeoutMinutes,
		MaxAllocated: t.conf.MaxAllocated,
	}
	results, err := vmaas.ProvisionTenantWorker(client, req)
	if err != nil {
		return r, err
	}
	out := &types.Result{Done: true}
	for _, w := range results {
		log.Notice(TaskName + ": " + w.InstanceType + " instance " + w.InstanceID + " joined the tenant cluster as node " + w.NodeName)
		out.Workers = append(out.Workers, types.Worker{InstanceType: w.InstanceType, InstanceID: w.InstanceID, RequestID: w.RequestID, VPCID: w.VPCID, NodeName: w.NodeName})
	}
	r.ProvisionVmaasTenantWorker = out
	return r, nil
}
