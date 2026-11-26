// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_launchlayer_nats_streams

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/create_launchlayer_nats_streams/types"
)

const (
	TaskName    = "create-launchlayer-nats-streams"
	Description = "Runs the real compute-api and vpc create-nats-streams.sh scripts against event-bus-csc as one-shot Pods"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.CreateLaunchlayerNatsStreams, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	keycloakSecretsDir := t.conf.KeycloakSecretsDir
	if keycloakSecretsDir == "" && r.ConfigureEventBusKeycloakRealm != nil {
		keycloakSecretsDir = r.ConfigureEventBusKeycloakRealm.SecretsDir
	}
	// Same standalone-run gap as seed-launch-layer-dh-credentials: a fresh
	// deploy-launch-layer run has no in-memory result from deploy-dsx-exchange's
	// earlier run, so fall back to the real, known-on-disk default.
	if keycloakSecretsDir == "" {
		keycloakSecretsDir = eventbus.DefaultKeycloakSecretsDir
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithHelperPodImage(t.conf.HelperPod)
	if err := launchlayer.CreateLaunchLayerNATSStreams(client, keycloakSecretsDir); err != nil {
		return r, err
	}
	r.CreateLaunchlayerNatsStreams = &types.Result{Done: true}
	return r, nil
}
