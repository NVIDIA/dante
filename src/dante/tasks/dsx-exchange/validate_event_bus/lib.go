// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_event_bus

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/validate_event_bus/types"
)

const (
	TaskName    = "validate-event-bus"
	Description = "Runs the full event-bus post-deploy check suite and fails the task (not just logs a warning) if any check fails -- this is the deploy's actual success signal"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateEventBus, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	secretsDir := t.conf.SecretsDir
	if secretsDir == "" && r.ConfigureEventBusKeycloakRealm != nil {
		secretsDir = r.ConfigureEventBusKeycloakRealm.SecretsDir
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithHelperPodImage(t.conf.HelperPod)
	if err := eventbus.Validate(client, secretsDir); err != nil {
		return r, err
	}
	r.ValidateEventBus = &types.Result{Passed: true}
	return r, nil
}
