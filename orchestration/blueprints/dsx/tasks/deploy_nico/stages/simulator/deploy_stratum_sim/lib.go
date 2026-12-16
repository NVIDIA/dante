// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/deploy_stratum_sim/types"
)

// Run deploys StratumSIM and records its endpoints before NICo releases start.
func Run(w tasks.WorkflowConfig, c types.Config, prior *stages.Results) (*types.Result, error) {
	if c.Enabled == nil || !*c.Enabled || (c.Skip != nil && *c.Skip) {
		log.Notice("deploy-stratum-sim skipped")
		return prior.DeployStratumSim, nil
	}
	sshClient, closeSSH, err := connection.Connect(w.SSH, w.Global.WorkspaceDir, "deploy-stratum-sim")
	if err != nil {
		return prior.DeployStratumSim, err
	}
	defer closeSSH()
	dryRun := danteexec.DefaultExecMode == "dry-run"
	cluster := kube.NewRemote(sshClient, w.GetKubeConfig(prior.Workflow), dryRun)
	httpClient := cluster.HTTPClient()
	defer httpClient.CloseIdleConnections()
	client := stratumsim.NewEquipmentClient(cluster, httpClient, dryRun)
	datasetFile, image := c.DatasetFile, c.Image
	if datasetFile == "" && prior.Workflow.SetEquipmentInventory != nil {
		datasetFile = prior.Workflow.SetEquipmentInventory.DatasetFile
	}
	imageBuild := c.Build
	imageBuild.ImageRegistry = c.ImageRegistry.WithDefaults(w.ImageRegistryDefaults())
	if (c.BuildImage != nil && *c.BuildImage) || (image == "" && imageBuild.ImageRegistry.Enabled() && (prior.BuildNicoSimulatorImages == nil)) {
		built, err := imagebuild.PrepareStratumSim(nico.NewRemoteClient(sshClient, w.GetKubeConfig(prior.Workflow)), c.BuildImage, imageBuild)
		if err != nil {
			return prior.DeployStratumSim, err
		}
		image = built
	} else if image == "" && prior.BuildNicoSimulatorImages != nil {
		image = prior.BuildNicoSimulatorImages.StratumImage
	}
	pullSecrets, err := stratumsim.PrepareImagePullSecrets(nico.NewRemoteClient(sshClient, w.GetKubeConfig(prior.Workflow)), image, c.Namespace, w.NGC.APIKey, c.ImagePullSecrets)
	if err != nil {
		return prior.DeployStratumSim, err
	}
	result, err := client.Deploy(context.Background(), stratumsim.Request{
		BuilderDesign: c.BuilderDesign,
		Workspace:     w.Global.WorkspaceDir, Namespace: c.Namespace, Name: c.Name,
		Image: image, DatasetFile: datasetFile, Racks: c.Racks,
		RedfishSerialFormat: c.RedfishSerialFormat,
		EndpointMode:        c.EndpointMode,
		ImagePullSecrets:    pullSecrets, CPURequest: c.CPURequest, CPULimit: c.CPULimit,
		MemoryRequest: c.MemoryRequest, MemoryLimit: c.MemoryLimit, TimeoutSeconds: c.TimeoutSeconds,
	})
	if err != nil {
		return prior.DeployStratumSim, err
	}
	prior.DeployStratumSim = &result
	return prior.DeployStratumSim, nil
}
