// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_k3s

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_k3s/types"
)

const (
	TaskName    = "deploy-nico-k3s"
	Description = "Installs the current host as an independently configured K3s server or agent for the NICo lab"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoK3s, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).DeployK3s(nico_lab.K3sRequest{
		Role: t.conf.Role, ServerURL: t.conf.ServerURL, TokenFile: t.conf.TokenFile,
		NodeIP: t.conf.NodeIP, Version: t.conf.Version, InstallScriptURL: t.conf.InstallScriptURL,
		InstallScriptPath: t.conf.InstallScriptPath, Disable: t.conf.Disable,
		UseSudo: t.conf.UseSudo == nil || *t.conf.UseSudo, KubeconfigOutput: t.conf.KubeconfigOutput,
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoK3s = &types.Result{Role: result.Role, ServerURL: result.ServerURL, KubeconfigPath: result.KubeconfigPath, TokenFile: result.TokenFile}
	return r, nil
}
