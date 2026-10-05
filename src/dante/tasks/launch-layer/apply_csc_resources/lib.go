// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_csc_resources

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/apply_csc_resources/types"
)

const (
	TaskName    = "apply-csc-resources"
	Description = "Applies the launchlayer-csc namespace, VaultAuth ServiceAccounts, and the DB/NGC/NATS secrets the csc Helm release needs"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ApplyCscResources, workflowConf: c}, nil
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
	// Same standalone-run gap as create-launchlayer-nats-streams: a fresh
	// deploy-launch-layer-csc run has no in-memory result from
	// deploy-dsx-exchange's earlier run, so fall back to the real,
	// known-on-disk default.
	if keycloakSecretsDir == "" {
		keycloakSecretsDir = eventbus.DefaultKeycloakSecretsDir
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithHelperPodImage(t.conf.HelperPod)
	if err := launchlayer.ApplyCSCResources(client, keycloakSecretsDir, t.conf.NGCLaunchlayerAPIKey); err != nil {
		return r, err
	}
	r.ApplyCscResources = &types.Result{Done: true}
	return r, nil
}
