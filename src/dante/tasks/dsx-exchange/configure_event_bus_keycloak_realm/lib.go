// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_event_bus_keycloak_realm

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/configure_event_bus_keycloak_realm/types"
)

const (
	TaskName    = "configure-event-bus-keycloak-realm"
	Description = "Creates a dedicated Keycloak realm and client-credentials clients for event-bus's auth-callout to validate against, reusing NICo's own Keycloak instance"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ConfigureEventBusKeycloakRealm, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	secretsDir := t.conf.SecretsDir
	if secretsDir == "" {
		secretsDir = eventbus.DefaultKeycloakSecretsDir
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	if err := eventbus.ConfigureKeycloakRealm(client, secretsDir, t.conf.FrontendURL); err != nil {
		return r, err
	}
	r.ConfigureEventBusKeycloakRealm = &types.Result{Configured: true, SecretsDir: secretsDir}
	return r, nil
}
