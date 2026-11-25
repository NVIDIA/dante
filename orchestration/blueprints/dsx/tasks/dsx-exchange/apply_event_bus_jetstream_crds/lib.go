// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_event_bus_jetstream_crds

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/apply_event_bus_jetstream_crds/types"
)

const (
	TaskName    = "apply-event-bus-jetstream-crds"
	Description = "Pulls the nats-event-bus chart and applies its nack subchart's JetStream CRDs directly, since helmfile/helm never install a subchart's own CRDs"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ApplyEventBusJetstreamCrds, workflowConf: c}, nil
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
	registry := t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults())
	if t.conf.Chart.Ref != "" {
		registry = registry.WithoutReferences(t.conf.Chart.Ref)
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry)
	if err := eventbus.ApplyJetstreamCRDs(client, t.conf.Chart); err != nil {
		return r, err
	}
	r.ApplyEventBusJetstreamCrds = &types.Result{Applied: true}
	return r, nil
}
