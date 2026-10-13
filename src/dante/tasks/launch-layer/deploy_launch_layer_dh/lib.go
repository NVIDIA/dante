// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_launch_layer_dh

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_launch_layer_dh/types"
)

const (
	TaskName    = "deploy-launch-layer-dh"
	Description = "Installs or upgrades the DH-tier \"inventory\" Helm release with the full layered values stack (inventory, baremetal-instance-controller, shard-allocation, compute-provisioning, vpc-shard)"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployLaunchLayerDh, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry).WithHelperPodImage(t.conf.HelperPod)
	selection := launchlayer.ChartSelection(t.conf.LaunchLayerVersion, t.conf.Chart)
	imageBuild := t.conf.ImageBuild
	imageBuild.ImageRegistry = t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults())
	selection, err = imagebuild.Prepare(client, t.conf.BuildImages, t.conf.GitLabRepo, imageBuild, imagebuild.DH, selection)
	if err != nil {
		return r, err
	}
	network := t.conf.TenantNetwork
	if network.Provider == "modeled-dpf" && network.RouteImage == "" {
		network.RouteImage, err = imageBuild.ImageRegistry.Resolve("nico-vm-router", "nico-local-router", "0.0.1")
		if err != nil {
			return r, err
		}
	}
	network, err = launchlayer.PrepareTenantNetworkPullSecret(client, network, imageBuild.ImageRegistry.NGCAPIKey)
	if err != nil {
		return r, err
	}
	if err := launchlayer.DeployLaunchLayerDHWithTenantNetwork(client, network, launchlayer.NICoSite{Organization: t.conf.NICoOrganization, SiteID: t.conf.NICoSiteID, NodeType: t.conf.NICoNodeType, SitePrefix: t.conf.NICoSitePrefix}, false, selection); err != nil {
		return r, err
	}
	chartRef, version := launchlayer.ResolveChart(selection)
	r.DeployLaunchLayerDh = &types.Result{Done: true, ChartRef: chartRef, Version: version, ChartValuesFiles: selection.ValuesFiles}
	return r, nil
}
