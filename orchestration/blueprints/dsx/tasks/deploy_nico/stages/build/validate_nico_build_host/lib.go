// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_build_host

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_build_host/types"
)

const (
	stageName = "validate-nico-build-host"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the validate-nico-build-host stage: Validates the Linux host,
// NICo checkout, tools, architecture, and free disk space before building
// images. It records its result on prior.ValidateNicoBuildHost so later stages
// can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ValidateNicoBuildHost, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	commands := t.conf.Commands
	if len(commands) == 0 {
		commands = []string{"git", "make", "docker", "helm", "helmfile", "python3"}
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateBuildHost(nico_lab.BuildHostRequest{
		SourcePath: t.conf.SourcePath, MinimumDiskGB: t.conf.MinimumDiskGB,
		RequireLinux:   t.conf.RequireLinux == nil || *t.conf.RequireLinux,
		Commands:       commands,
		InstallMissing: t.conf.InstallMissing == nil || *t.conf.InstallMissing,
	})
	if err != nil {
		return err
	}
	prior.ValidateNicoBuildHost = &types.Result{
		OperatingSystem: result.OperatingSystem, Architecture: result.Architecture,
		FreeDiskGB: result.FreeDiskGB, Commands: result.Commands,
	}
	return nil
}
