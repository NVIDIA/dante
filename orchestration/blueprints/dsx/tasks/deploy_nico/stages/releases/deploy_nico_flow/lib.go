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
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_flow/types"
)

const (
	stageName = "deploy-nico-flow"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-flow stage: Installs or upgrades the NICo Flow
// Helm release. It records its result on prior.DeployNicoFlow so later stages
// can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoFlow, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-flow skipped")
		return nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if prior.ConfigureNico != nil {
		if source == "" {
			source = prior.ConfigureNico.SourcePath
		}
		if values == "" {
			values = prior.ConfigureNico.Flow
		}
	}
	if values == "" && source != "" {
		values = filepath.Join(source, filepath.FromSlash(nico.FlowChartPath), "values.yaml")
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	imageDefaults := map[string]any{}
	if prior.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(prior.BuildNicoImages.Registry, prior.BuildNicoImages.Tag)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	chartPath := defaultChartPath(conf.ChartPath, source, prior)
	conf.Config.ChartPath = chartPath
	manage := conf.Manage == nil || *conf.Manage
	if manage && (conf.PrepareDependencies == nil || *conf.PrepareDependencies) {
		if err := client.PrepareFlow(nico.FlowPreparationRequest{SourcePath: source, ChartPath: chartPath, ValuesPath: values}); err != nil {
			return err
		}
	}
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: stageName, RelativeChart: nico.FlowChartPath,
		RelativeValues: nico.FlowChartPath + "/values.yaml",
		Release:        "flow", Namespace: "flow",
		Values: imageDefaults,
	}, func(request nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeployFlow(nico.FlowRequest{ChartRequest: request})
	})
	if err != nil {
		return err
	}
	prior.DeployNicoFlow = &result
	return nil
}

// defaultChartPath returns the configured chart path, or the Flow chart in the
// NICo checkout. configure-nico records where it found the chart's own values
// file, which also covers a checkout that still has the earlier chart layout.
// A custom values file does not move the chart, and a different source
// checkout uses its own chart.
func defaultChartPath(configured, source string, prior *stages.Results) string {
	if configured != "" {
		return configured
	}
	if prior != nil && prior.ConfigureNico != nil && prior.ConfigureNico.Flow != "" && filepath.Clean(source) == filepath.Clean(prior.ConfigureNico.SourcePath) {
		return filepath.Dir(prior.ConfigureNico.Flow)
	}
	return filepath.Join(source, filepath.FromSlash(nico.FlowChartPath))
}
