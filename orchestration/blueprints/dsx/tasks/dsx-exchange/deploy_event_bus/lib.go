// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_event_bus

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/deploy_event_bus/types"
)

const (
	TaskName    = "deploy-event-bus"
	Description = "Installs or upgrades the six event-bus Helm releases (envoy-gateway, vault-secrets-operator, event-bus-resources-{csc,dh}, nats-event-bus-{csc,dh}) in dependency order"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployEventBus, workflowConf: c}, nil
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
	for _, selection := range t.conf.Releases {
		if selection.Ref != "" {
			registry = registry.WithoutReferences(selection.Ref)
		}
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry)
	imageBuild := t.conf.ImageBuild
	imageBuild.ImageRegistry = t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults())
	releases, err := imagebuild.PrepareExchange(client, t.conf.BuildImages, t.conf.GitLabRepo, imageBuild, t.conf.Releases)
	if err != nil {
		return r, err
	}
	if err := eventbus.DeployReleases(client, releases); err != nil {
		return r, err
	}
	r.DeployEventBus = &types.Result{Deployed: true}
	return r, nil
}
