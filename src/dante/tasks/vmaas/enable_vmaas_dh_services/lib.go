// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/enable_vmaas_dh_services/types"
)

const (
	TaskName    = "enable-vmaas-dh-services"
	Description = "Upgrades the DH launch-layer release with the VMaaS services enabled (virtual-instance-controller, vm-image-controller, vm-images, sg-shard); run after install-vmaas-tenant-virtualization"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.EnableVmaasDhServices, workflowConf: c}, nil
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
	if err := launchlayer.DeployLaunchLayerDHWithVMaaSServices(client); err != nil {
		return r, err
	}
	r.EnableVmaasDhServices = &types.Result{Done: true}
	return r, nil
}
