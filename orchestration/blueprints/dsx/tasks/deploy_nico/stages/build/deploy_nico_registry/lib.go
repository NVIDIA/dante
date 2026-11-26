// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/deploy_nico_registry/types"
)

const (
	stageName = "deploy-nico-registry"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-registry stage: Deploys an idempotent
// persistent OCI registry for NICo lab images. It records its result on
// prior.DeployNicoRegistry so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoRegistry, err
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
	result, err := nico_lab.NewClient(sshClient).DeployRegistry(nico_lab.RegistryRequest{
		Name: t.conf.Name, Image: t.conf.Image, Address: t.conf.Address,
		Port: t.conf.Port, DataVolume: t.conf.DataVolume,
	})
	if err != nil {
		return err
	}
	prior.DeployNicoRegistry = &types.Result{Name: result.Name, Endpoint: result.Endpoint, Created: result.Created}
	return nil
}
