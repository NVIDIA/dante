// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_cnpg_shared_cluster

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_cnpg_shared_cluster/types"
)

const (
	TaskName    = "deploy-cnpg-shared-cluster"
	Description = "Installs or upgrades the shared CloudNativePG Postgres cluster backing shardAllocation and the CSC-tier services"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployCnpgSharedCluster, workflowConf: c}, nil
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
	if err := launchlayer.DeployCNPGSharedCluster(client, t.conf.ValuesFiles...); err != nil {
		return r, err
	}
	r.DeployCnpgSharedCluster = &types.Result{Done: true}
	return r, nil
}
