// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_registry

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_registry/types"
)

const (
	stageName = "validate-nico-registry"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the validate-nico-registry stage: Validates registry
// reachability and the requested NICo image manifests. It records its result
// on prior.ValidateNicoRegistry so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ValidateNicoRegistry, err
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
	result, err := nico_lab.NewClient(sshClient).ValidateRegistry(nico_lab.RegistryValidationRequest{
		Endpoint: t.conf.Endpoint, Scheme: t.conf.Scheme, Images: t.conf.Images, Tag: t.conf.Tag,
	})
	if err != nil {
		return err
	}
	prior.ValidateNicoRegistry = &types.Result{Endpoint: result.Endpoint, Reachable: result.Reachable, VerifiedImages: result.VerifiedImages}
	return nil
}
