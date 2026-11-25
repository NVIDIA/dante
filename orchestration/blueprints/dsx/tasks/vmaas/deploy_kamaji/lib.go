// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_kamaji

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/deploy_kamaji/types"
)

const (
	TaskName    = "deploy-kamaji"
	Description = "Installs or upgrades the Kamaji operator that hosts the VMaaS tenant control plane"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployKamaji, workflowConf: c}, nil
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
	req := vmaas.KamajiRequest{
		ValuesFiles: t.conf.ValuesFiles,
		Namespace:   t.conf.Namespace, Version: t.conf.Version,
		ImageRepository: t.conf.ImageRepository, ImageTag: t.conf.ImageTag,
		EtcdStorageClass: t.conf.EtcdStorageClass, DataStore: t.conf.DataStore,
	}
	if err := vmaas.DeployKamaji(client, req); err != nil {
		return r, err
	}
	r.DeployKamaji = &types.Result{Done: true, Namespace: t.conf.Namespace, DataStore: t.conf.DataStore}
	return r, nil
}
