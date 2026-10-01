// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_event_bus_ngc_creds

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/seed_event_bus_ngc_creds/types"
)

const (
	TaskName    = "seed-event-bus-ngc-creds"
	Description = "Seeds the real NGC API key into Vault and adds the private NGC Helm repo nats-event-bus is published to"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.SeedEventBusNgcCreds, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	apiKey := t.workflowConf.NGC.APIKey
	if apiKey == "" {
		return r, fmt.Errorf("%s requires ngc.api_key (set NGC_CLI_API_KEY or NGC_PERSONAL_API_KEY)", TaskName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	if err := eventbus.SeedNGCCreds(client, apiKey); err != nil {
		return r, err
	}
	r.SeedEventBusNgcCreds = &types.Result{Seeded: true}
	return r, nil
}
