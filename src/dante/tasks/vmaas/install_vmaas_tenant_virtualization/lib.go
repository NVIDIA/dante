// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_tenant_virtualization

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/install_vmaas_tenant_virtualization/types"
)

const (
	TaskName    = "install-vmaas-tenant-virtualization"
	Description = "Installs the VMaaS tenant cluster's VM stack (KubeVirt operator + CR, CDI operator + CR, longhorn, gpu-operator) and waits for KubeVirt and CDI to report Deployed"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.InstallVmaasTenantVirtualization, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	useEmulation := t.conf.UseEmulation != nil && *t.conf.UseEmulation
	req := vmaas.TenantVirtualizationRequest{
		Releases:                      t.conf.Releases,
		KubeVirtImageRepositoryPrefix: t.conf.KubeVirtImageRepositoryPrefix,
		CDIImageRepositoryPrefix:      t.conf.CDIImageRepositoryPrefix,
		CDIPullSecretName:             t.conf.CDIPullSecretName,
		PullSecretName:                t.conf.PullSecretName, NGCAPIKey: t.conf.NGCLaunchlayerAPIKey,
		UseEmulation: useEmulation, SkipGPUOperator: t.conf.SkipGPUOperator != nil && *t.conf.SkipGPUOperator,
		LabSizing:      t.conf.LabSizing != nil && *t.conf.LabSizing,
		SkipKyverno:    t.conf.SkipKyverno != nil && *t.conf.SkipKyverno,
		TimeoutSeconds: t.conf.TimeoutSeconds,
	}
	if t.conf.LabSizing != nil && *t.conf.LabSizing {
		log.Notice(TaskName + ": longhorn lab sizing is ON (one replica of each CSI sidecar and of the UI)")
	}
	if useEmulation {
		log.Notice(TaskName + ": KubeVirt useEmulation is ON (lab knob for workers without /dev/kvm); turn it off once nested virtualization is enabled")
	}
	if err := vmaas.InstallTenantVirtualization(client, req); err != nil {
		return r, err
	}
	r.InstallVmaasTenantVirtualization = &types.Result{Done: true, UseEmulation: useEmulation}
	return r, nil
}
