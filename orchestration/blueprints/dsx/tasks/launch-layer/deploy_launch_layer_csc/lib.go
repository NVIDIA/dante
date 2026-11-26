// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_csc

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_launch_layer_csc/types"
)

const (
	TaskName    = "deploy-launch-layer-csc"
	Description = "Installs or upgrades the CSC-tier \"csc\" Helm release (settings, tenant-mgmt, vpc, compute-api, events, events-monitor)"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployLaunchLayerCsc, workflowConf: c}, nil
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
	if keycloakSecretsDir == "" {
		keycloakSecretsDir = eventbus.DefaultKeycloakSecretsDir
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry).WithHelperPodImage(t.conf.HelperPod)
	selection := launchlayer.ChartSelection(t.conf.LaunchLayerVersion, t.conf.Chart)
	imageBuild := t.conf.ImageBuild
	imageBuild.ImageRegistry = t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults())
	selection, err = imagebuild.Prepare(client, t.conf.BuildImages, t.conf.GitLabRepo, imageBuild, imagebuild.CSC, selection)
	if err != nil {
		return r, err
	}
	if err := launchlayer.DeployLaunchLayerCSC(client, keycloakSecretsDir, t.conf.NGCLaunchlayerAPIKey, selection); err != nil {
		return r, err
	}
	chartRef, version := launchlayer.ResolveChart(selection)
	r.DeployLaunchLayerCsc = &types.Result{Done: true, ChartRef: chartRef, Version: version}
	return r, nil
}
