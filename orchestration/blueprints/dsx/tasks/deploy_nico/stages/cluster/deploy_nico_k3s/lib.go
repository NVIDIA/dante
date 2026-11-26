// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_k3s

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_k3s/types"
)

const (
	stageName = "deploy-nico-k3s"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-k3s stage: Installs the current host as an
// independently configured K3s server or agent for the NICo lab. It records
// its result on prior.DeployNicoK3s so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoK3s, err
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
	result, err := nico_lab.NewClient(sshClient).DeployK3s(nico_lab.K3sRequest{
		Role: t.conf.Role, ServerURL: t.conf.ServerURL, TokenFile: t.conf.TokenFile,
		NodeIP: t.conf.NodeIP, Version: t.conf.Version, InstallScriptURL: t.conf.InstallScriptURL,
		InstallScriptPath: t.conf.InstallScriptPath, Disable: t.conf.Disable,
		UseSudo: t.conf.UseSudo == nil || *t.conf.UseSudo, KubeconfigOutput: t.conf.KubeconfigOutput,
	})
	if err != nil {
		return err
	}
	prior.DeployNicoK3s = &types.Result{Role: result.Role, ServerURL: result.ServerURL, KubeconfigPath: result.KubeconfigPath, TokenFile: result.TokenFile}
	return nil
}
