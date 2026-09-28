// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_prerequisites

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/dpf/destroy_nico_prerequisites/types"
)

const (
	stageName = "destroy-nico-prerequisites"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-prerequisites stage: Runs the unified NICo
// repository prerequisite cleanup contract. It records its result on
// prior.DestroyNicoPrerequisites so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoPrerequisites, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && prior.Deploy.ConfigureNico != nil {
		sourcePath = prior.Deploy.ConfigureNico.SourcePath
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).DestroyPrerequisites(nico.DestroyPrerequisitesRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, SourcePath: sourcePath,
	})
	if err != nil {
		return err
	}
	prior.DestroyNicoPrerequisites = &types.Result{Removed: result.Removed}
	return nil
}
