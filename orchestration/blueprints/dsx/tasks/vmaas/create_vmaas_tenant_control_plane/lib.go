// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_vmaas_tenant_control_plane

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/create_vmaas_tenant_control_plane/types"
)

const (
	TaskName    = "create-vmaas-tenant-control-plane"
	Description = "Applies the Kamaji TenantControlPlane for the VMaaS tenant cluster and waits for it to serve"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.CreateVmaasTenantControlPlane, workflowConf: c}, nil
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
	req := vmaas.TenantControlPlaneRequest{
		Images:    t.conf.Images,
		Namespace: t.conf.TenantNamespace, Name: t.conf.Name, DataStore: t.conf.DataStore,
		TenantAPIIP: t.conf.TenantAPIIP, KubernetesVersion: t.conf.KubernetesVersion, Replicas: t.conf.Replicas,
		ServiceCIDR: t.conf.ServiceCIDR, PodCIDR: t.conf.PodCIDR, KonnectivityVersion: t.conf.KonnectivityVersion,
		TimeoutSeconds: t.conf.TimeoutSeconds,
	}
	result, err := vmaas.CreateTenantControlPlane(client, req)
	if err != nil {
		return r, err
	}
	log.Notice(TaskName + ": tenant API at " + result.Endpoint + ", kubeconfig secret " + result.KubeconfigSecret)
	r.CreateVmaasTenantControlPlane = &types.Result{
		Done: true, TenantNamespace: t.conf.TenantNamespace, Name: t.conf.Name,
		Endpoint: result.Endpoint, KubeconfigSecret: result.KubeconfigSecret,
	}
	return r, nil
}
