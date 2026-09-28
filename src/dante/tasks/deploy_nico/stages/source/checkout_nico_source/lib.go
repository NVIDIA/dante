// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package checkout_nico_source

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/source/checkout_nico_source/types"
)

const (
	stageName = "checkout-nico-source"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the checkout-nico-source stage: Clones or updates a pinned
// unified NICo source checkout. It records its result on
// prior.CheckoutNicoSource so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.CheckoutNicoSource, err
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
	result, err := nico_lab.NewClient(sshClient).CheckoutSource(nico_lab.SourceCheckoutRequest{
		Repository: t.conf.Repository, Revision: t.conf.Revision, SourcePath: t.conf.SourcePath,
		Update:            t.conf.Update == nil || *t.conf.Update,
		IncludeSubmodules: t.conf.IncludeSubmodules == nil || *t.conf.IncludeSubmodules,
	})
	if err != nil {
		return err
	}
	prior.CheckoutNicoSource = &types.Result{
		Repository: result.Repository, Revision: result.Revision, SourcePath: result.SourcePath,
	}
	return nil
}
