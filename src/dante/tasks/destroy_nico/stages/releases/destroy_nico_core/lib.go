// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_core

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_core/types"
)

const (
	stageName = "destroy-nico-core"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-core stage: Uninstalls the NICo Core Helm
// release. It records its result on prior.DestroyNicoCore so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoCore, err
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
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).DestroyRelease(nico.DestroyReleaseRequest{
		Phase: stageName, Release: "nico", Namespace: "nico-system",
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return err
	}
	prior.DestroyNicoCore = &types.Result{Release: result.Release, Removed: result.Removed}
	return nil
}
