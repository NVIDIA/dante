// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/enable_vmaas_dh_services/types"
)

const (
	TaskName    = "enable-vmaas-dh-services"
	Description = "Upgrades the DH launch-layer release with the VMaaS services enabled (virtual-instance-controller, vm-image-controller, vm-images, sg-shard); run after install-vmaas-tenant-virtualization"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.EnableVmaasDhServices, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

// chartSelection keeps this upgrade on the chart deploy-launch-layer-dh
// installed: explicit chart override, then launch_layer_version, then the
// chart deploy-launch-layer-dh resolved in the same run, then the default.
// Without this the task re-deployed the hardcoded default and silently
// downgraded a release that had been pinned to another version.
func (t Task) chartSelection(r tasks.WorkflowResults) nico_types.HelmReleaseOverride {
	selection := launchlayer.ChartSelection(t.conf.LaunchLayerVersion, t.conf.Chart)
	if selection.Ref == "" && selection.Version == "" && r.DeployLaunchLayerDh != nil && (r.DeployLaunchLayerDh.Version != "" || r.DeployLaunchLayerDh.ChartRef != "") {
		if r.DeployLaunchLayerDh.ChartRef != launchlayer.DefaultChartRef {
			selection.Ref = r.DeployLaunchLayerDh.ChartRef
		}
		selection.Version = r.DeployLaunchLayerDh.Version
	}
	// global.defaults.launch_layer_version populates the task's own version,
	// even when it selects the very same DH chart. Preserve that run's source
	// image values in this case too; a different chart/version stays independent.
	if dh := r.DeployLaunchLayerDh; dh != nil {
		ref, version := launchlayer.ResolveChart(selection)
		if ref == dh.ChartRef && version == dh.Version {
			selection.ValuesFiles = append(append([]string(nil), dh.ChartValuesFiles...), selection.ValuesFiles...)
		}
	}
	return selection
}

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
	selection := t.chartSelection(r)
	registry := t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults())
	if selection.Ref != "" {
		registry = registry.WithoutReferences(selection.Ref)
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry).WithHelperPodImage(t.conf.HelperPod)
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
	if err := launchlayer.DeployLaunchLayerDHWithTenantNetwork(client, network, launchlayer.NICoSite{Organization: t.conf.NICoOrganization, SiteID: t.conf.NICoSiteID, NodeType: t.conf.NICoNodeType, SitePrefix: t.conf.NICoSitePrefix}, true, selection); err != nil {
		return r, err
	}
	chartRef, version := launchlayer.ResolveChart(selection)
	r.EnableVmaasDhServices = &types.Result{Done: true, ChartRef: chartRef, Version: version}
	return r, nil
}
