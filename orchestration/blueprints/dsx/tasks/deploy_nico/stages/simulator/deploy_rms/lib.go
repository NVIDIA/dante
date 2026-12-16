// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/deploy_rms/types"
	"strings"
)

// Run installs RMS before the NICo releases using an explicit or earlier-built image.
func Run(w tasks.WorkflowConfig, c types.Config, prior *stages.Results) (*types.Result, error) {
	if c.Enabled == nil || !*c.Enabled || (c.Skip != nil && *c.Skip) {
		return prior.DeployRms, nil
	}
	req := request(w, c, prior)
	if err := rms_deploy.ValidateRequest(req); err != nil {
		return prior.DeployRms, err
	}
	ssh, closeSSH, err := connection.Connect(w.SSH, w.Global.WorkspaceDir, "deploy-rms")
	if err != nil {
		return prior.DeployRms, err
	}
	defer closeSSH()
	// Only an explicitly configured remote kubeconfig belongs on the SSH target.
	result, err := rms_deploy.NewClient(ssh, w.K8s.KubeConfigPath).Deploy(context.Background(), req)
	prior.DeployRms = &result
	return prior.DeployRms, err
}
func request(w tasks.WorkflowConfig, c types.Config, prior *stages.Results) rms_deploy.Request {
	repository, tag := c.ImageRepository, c.ImageTag
	if repository == "" && tag == "" && c.SourcePath == "" && c.Revision == "" && prior.BuildNicoSimulatorImages != nil {
		image := prior.BuildNicoSimulatorImages.RMSImage
		if split := strings.LastIndex(image, ":"); split > strings.LastIndex(image, "/") {
			repository, tag = image[:split], image[split+1:]
		}
	}
	registry := c.ChartRegistry.WithDefaults(w.ChartRegistryDefaults())
	if c.ChartPath != "" {
		registry = registry.WithoutReferences(c.ChartPath)
	}
	return rms_deploy.Request{
		ChartRegistry: registry,
		ImageRegistry: c.ImageRegistry.WithDefaults(w.ImageRegistryDefaults()),
		Repository:    c.Repository, Revision: c.Revision, SourcePath: c.SourcePath,
		ChartPath: c.ChartPath, ValuesPath: c.ValuesPath, Values: c.Values,
		ImageRepository: repository, ImageTag: tag, Namespace: c.Namespace,
		Release: c.Release, DatabaseMode: c.DatabaseMode, ImagePullSecret: c.ImagePullSecret,
		SwitchMTLS: c.SwitchMTLS != nil && *c.SwitchMTLS,
		Insecure:   c.Insecure != nil && *c.Insecure, WaitTimeoutSeconds: c.WaitTimeoutSeconds,
	}
}
