// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_flow

import (
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_flow/types"
)

const (
	TaskName    = "deploy-nico-flow"
	Description = "Installs or upgrades the NICo Flow, PSM, and NSM Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoFlow, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-flow skipped")
		return r, nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.Flow
		}
	}
	if values == "" && source != "" {
		values = filepath.Join(source, "helm", "charts", "nico-flow", "values.yaml")
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	imageDefaults := map[string]any{}
	if r.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(r.BuildNicoImages.Registry, r.BuildNicoImages.Tag)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	chartPath := conf.ChartPath
	if chartPath == "" {
		chartPath = filepath.Join(source, "helm", "charts", "nico-flow")
	}
	manage := conf.Manage == nil || *conf.Manage
	if manage && (conf.PrepareDependencies == nil || *conf.PrepareDependencies) {
		if err := client.PrepareFlow(nico.FlowPreparationRequest{SourcePath: source, ChartPath: chartPath, ValuesPath: values}); err != nil {
			return r, err
		}
	}
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm/charts/nico-flow",
		RelativeValues: "helm/charts/nico-flow/values.yaml",
		Release:        "flow", Namespace: "flow",
		Values: imageDefaults,
	}, func(request nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeployFlow(nico.FlowRequest{
			ChartRequest:       request,
			DirectPodEndpoints: t.conf.DirectPodEndpoints != nil && *t.conf.DirectPodEndpoints,
		})
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoFlow = &result
	return r, nil
}
