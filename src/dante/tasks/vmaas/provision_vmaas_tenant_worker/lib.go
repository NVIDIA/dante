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
	Description = "Requests a cluster-node instance through compute-api and waits until LaunchLayer reports it RUNNING and the tenant cluster reports the node Ready"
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
		InstanceType: t.conf.InstanceType, HostOSProfile: t.conf.HostOSProfile,
		OrgID: t.conf.OrgID, UserID: t.conf.UserID, Username: t.conf.Username,
		VPCID: t.conf.VPCID, VPCName: t.conf.VPCName, SSHPublicKeyPath: t.conf.SSHPublicKeyPath,
		CSCNamespace: t.conf.CSCNamespace, DHNamespace: t.conf.DHNamespace, TimeoutMinutes: t.conf.TimeoutMinutes,
		MaxAllocated: t.conf.MaxAllocated,
	}
	result, err := vmaas.ProvisionTenantWorker(client, req)
	if err != nil {
		return r, err
	}
	log.Notice(TaskName + ": instance " + result.InstanceID + " joined the tenant cluster as node " + result.NodeName)
	r.ProvisionVmaasTenantWorker = &types.Result{
		Done: true, InstanceID: result.InstanceID, RequestID: result.RequestID, VPCID: result.VPCID, NodeName: result.NodeName,
	}
	return r, nil
}
