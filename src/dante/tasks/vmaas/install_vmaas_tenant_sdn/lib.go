// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_tenant_sdn

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/install_vmaas_tenant_sdn/types"
)

const (
	TaskName    = "install-vmaas-tenant-sdn"
	Description = "Installs the VMaaS tenant cluster's SDN stack (multus, frr-k8s, ovn-kubernetes overlay mode, reflector, SR-IOV device plugin) into the tenant control plane ahead of the first worker"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.InstallVmaasTenantSdn, workflowConf: c}, nil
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
	req := vmaas.TenantSDNRequest{
		SkipSRIOVDevicePlugin:  *t.conf.SkipSRIOVDevicePlugin,
		SRIOVResourceConfig:    t.conf.SRIOVResourceConfig,
		SRIOVDevicePluginImage: t.conf.SRIOVDevicePluginImage,
		SRIOVNodeSelector:      t.conf.SRIOVNodeSelector,
		MirrorNamespace:        t.conf.MirrorNamespace, MirrorSecretName: t.conf.MirrorSecretName,
		PullSecretName: t.conf.PullSecretName, NGCAPIKey: t.conf.NGCLaunchlayerAPIKey,
		ServiceCIDR: t.conf.ServiceCIDR, PodNetwork: t.conf.PodNetwork, CoreDNSClusterIP: t.conf.CoreDNSClusterIP,
		PodMTU: t.conf.PodMTU, ImageRepositoryPrefix: t.conf.ImageRepositoryPrefix,
	}
	result, err := vmaas.InstallTenantSDN(client, req)
	if err != nil {
		return r, err
	}
	log.Notice(TaskName + ": SDN releases registered against " + result.APIServer)
	r.InstallVmaasTenantSdn = &types.Result{Done: true, APIServer: result.APIServer}
	return r, nil
}
