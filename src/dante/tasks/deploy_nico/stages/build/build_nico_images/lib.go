// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
)

const (
	stageName = "build-nico-images"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the build-nico-images stage: Builds and publishes unified NICo
// images, including machine-a-tron by default. It records its result on
// prior.BuildNicoImages so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.BuildNicoImages, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	sourceRevision := t.conf.SourceRevision
	if sourceRevision == "" && prior.CheckoutNicoSource != nil {
		sourceRevision = prior.CheckoutNicoSource.Revision
	}
	result, err := nico_lab.NewClient(sshClient).BuildImages(nico_lab.BuildImagesRequest{
		BuildCache:     t.conf.BuildCache,
		SourceRevision: sourceRevision,
		ImageRegistry:  t.conf.ImageRegistry,
		ChartRegistry:  t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()),
		SourcePath:     t.conf.SourcePath, Registry: t.conf.Registry, Tag: t.conf.Tag,
		Target: t.conf.Target, BuilderName: t.conf.BuilderName, PackagingBuilderName: t.conf.PackagingBuilderName,
		BFBKernelVersion:    t.conf.BFBKernelVersion,
		RegistryInsecure:    t.conf.RegistryInsecure == nil || *t.conf.RegistryInsecure,
		IncludeMachineATron: t.conf.IncludeMachineATron == nil || *t.conf.IncludeMachineATron,
		DPFEnabled:          t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled,
		DPFChartVersion:     t.conf.DPF.ChartVersion,
		DPFBuildVersion:     t.conf.DPF.BuildVersion,
		Timeout:             t.conf.TimeoutSeconds,
	})
	if err != nil {
		return err
	}
	prior.BuildNicoImages = &types.Result{
		SourcePath: result.SourcePath, Registry: result.Registry, Tag: result.Tag, Target: result.Target,
		Architecture: result.Architecture, Images: result.Images,
		DPFEnabled: result.DPFEnabled, DPFCharts: result.DPFCharts,
	}
	return nil
}
