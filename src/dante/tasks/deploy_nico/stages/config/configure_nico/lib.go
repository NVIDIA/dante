// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
)

const (
	stageName = "configure-nico"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the configure-nico stage: Discovers and validates site-specific
// NVIDIA Infrastructure Controller configuration. It records its result on
// prior.ConfigureNico so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ConfigureNico, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("configure-nico skipped")
		return nil
	}
	requireAll := t.conf.RequireAll == nil || *t.conf.RequireAll
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	// Public NICo keeps Flow outside the umbrella chart's charts directory.
	configured, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).Configure(nico.ConfigureRequest{
		SourcePath:      t.conf.SourcePath,
		ConfigDirectory: t.conf.ConfigDirectory,
		FlowValuesPath:  t.conf.FlowValuesPath,
		RequireAll:      requireAll,
	})
	if err != nil {
		return err
	}
	prior.ConfigureNico = &types.Result{
		SourcePath:    configured.SourcePath,
		Prerequisites: configured.Paths.Prerequisites,
		Core:          configured.Paths.Core,
		REST:          configured.Paths.REST,
		Flow:          configured.Paths.Flow,
		SiteAgent:     configured.Paths.SiteAgent,
		MetalLB:       configured.Paths.MetalLB,
	}
	return nil
}
