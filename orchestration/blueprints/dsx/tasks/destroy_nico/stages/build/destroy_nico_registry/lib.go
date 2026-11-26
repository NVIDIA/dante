// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/build/destroy_nico_registry/types"
)

const (
	stageName = "destroy-nico-registry"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-registry stage: Removes the explicitly named
// remote NICo registry container and optional data volume. It records its
// result on prior.DestroyNicoRegistry so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoRegistry, err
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
	result, err := nico_lab.NewClient(sshClient).DestroyRegistry(nico_lab.DestroyRegistryRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, Name: t.conf.Name,
		DataVolume: t.conf.DataVolume, RemoveDataVolume: t.conf.RemoveDataVolume != nil && *t.conf.RemoveDataVolume,
	})
	if err != nil {
		return err
	}
	prior.DestroyNicoRegistry = &types.Result{
		Name: result.Name, Removed: result.Removed, DataVolume: result.DataVolume,
		DataVolumeRemoved: result.DataVolumeRemoved,
	}
	return nil
}
