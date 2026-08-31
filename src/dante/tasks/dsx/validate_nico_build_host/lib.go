// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_build_host

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_build_host/types"
)

const (
	TaskName    = "validate-nico-build-host"
	Description = "Validates the Linux host, NICo checkout, tools, architecture, and free disk space before building images"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNicoBuildHost, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	commands := t.conf.Commands
	if len(commands) == 0 {
		commands = []string{"git", "make", "docker", "helmfile"}
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateBuildHost(nico_lab.BuildHostRequest{
		SourcePath: t.conf.SourcePath, MinimumDiskGB: t.conf.MinimumDiskGB,
		RequireLinux: t.conf.RequireLinux == nil || *t.conf.RequireLinux, Commands: commands,
	})
	if err != nil {
		return r, err
	}
	r.ValidateNicoBuildHost = &types.Result{
		OperatingSystem: result.OperatingSystem, Architecture: result.Architecture,
		FreeDiskGB: result.FreeDiskGB, Commands: result.Commands,
	}
	return r, nil
}
