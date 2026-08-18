// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_core/types"
)

const (
	TaskName    = "deploy-nico-core"
	Description = "Installs or upgrades the NICo Core Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoCore, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-core skipped")
		return r, nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.Core
		}
	}
	conf := t.conf
	conf.ValuesPath = values
	imageDefaults := map[string]any{}
	if r.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(
			shared.CoreImageRepository(r.BuildNicoImages.Registry, r.BuildNicoImages.Images),
			r.BuildNicoImages.Tag,
		)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	result, err := shared.DeployWith(client, conf, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm", RelativeValues: "helm-prereqs/values/nico-core.yaml",
		Release: "nico", Namespace: "nico-system",
		RequiredNamespaces: []string{"forge-system"},
		Values:             imageDefaults,
	}, func(req nico.ChartRequest) (nico.PhaseResult, error) {
		if err := client.WaitForPostgreSQLWritable(nico.PostgreSQLReadinessRequest{}); err != nil {
			return nico.PhaseResult{}, err
		}
		return client.DeployChart(req)
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoCore = &result
	return r, nil
}
