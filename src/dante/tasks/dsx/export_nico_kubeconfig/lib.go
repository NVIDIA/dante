// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package export_nico_kubeconfig

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/export_nico_kubeconfig/types"
)

const (
	TaskName    = "export-nico-kubeconfig"
	Description = "Securely exports the remote NICo MicroK8s kubeconfig into the current DANTE run report"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ExportNicoKubeconfig, workflowConf: c}, nil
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).ExportMicrok8sKubeconfig(nico_lab.KubeconfigExportRequest{
		SudoPassword: sudoPassword,
		OutputPath:   t.conf.OutputPath,
	})
	if err != nil {
		return r, err
	}
	r.ExportNicoKubeconfig = &types.Result{
		OutputPath:     result.OutputPath,
		CurrentContext: result.CurrentContext,
		Server:         result.Server,
	}
	log.Notice("NICo kubeconfig exported", "output_path", result.OutputPath, "context", result.CurrentContext, "server", result.Server)
	return r, nil
}
