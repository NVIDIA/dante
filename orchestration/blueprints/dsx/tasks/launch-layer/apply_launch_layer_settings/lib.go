// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_launch_layer_settings

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/apply_launch_layer_settings/types"
)

const (
	TaskName    = "apply-launch-layer-settings"
	Description = "PATCHes the embedded settings bootstrap payload (host OS, VM and cluster-node profiles) into the running LaunchLayer settings service and verifies it read back"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ApplyLaunchLayerSettings, workflowConf: c}, nil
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
	req := launchlayer.SettingsPatchRequest{Namespace: t.conf.Namespace, ServiceName: t.conf.ServiceName, Username: t.conf.Username, SandboxImage: t.conf.SandboxImage}
	if err := launchlayer.ApplyLaunchLayerSettings(client, req); err != nil {
		return r, err
	}
	r.ApplyLaunchLayerSettings = &types.Result{Done: true}
	return r, nil
}
