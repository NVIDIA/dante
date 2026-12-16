// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package build_nico_simulator_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
)

const stageName = "build-nico-simulator-images"

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the build-nico-simulator-images stage: Clones pinned Stratum
// and RMS sources, builds native images and publishes them to the configured
// registry. It records its result on prior.BuildNicoSimulatorImages so later
// stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.BuildNicoSimulatorImages, err
}

func (t stage) run(prior *stages.Results) error {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return nil
	}
	ssh, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(ssh).BuildSimulatorImages(nico_lab.SimulatorBuildRequest{BuilderName: c.BuilderName, WorkDirectory: c.WorkDirectory, SkipStratum: c.SkipStratum != nil && *c.SkipStratum, GitConfigPath: c.GitConfigPath, ImageRegistry: c.ImageRegistry, BuildFleetNetwork: c.BuildFleetNetwork != nil && *c.BuildFleetNetwork, StratumPatchPath: c.StratumPatchPath, StratumPatchSHA256: c.StratumPatchSHA256, SourceRoot: c.SourceRoot, StratumRepository: c.StratumRepository, StratumRevision: c.StratumRevision, RMSRepository: c.RMSRepository, RMSRevision: c.RMSRevision, Registry: c.Registry, BazelPath: c.BazelPath, BazelCachePath: c.BazelCachePath, Jobs: c.Jobs, TimeoutSeconds: c.TimeoutSeconds})
	if err != nil {
		return err
	}
	v := types.Result(result)
	prior.BuildNicoSimulatorImages = &v
	return nil
}
