// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_rms_stratumsim_assets

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/assets"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_rms_stratumsim_assets/types"
)

const TaskName = "prepare-rms-stratumsim-assets"
const Description = "Stages the RMS Helm chart and optional owned simulator registry Secrets"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.PrepareRmsStratumsimAssets, workflowConf: c}, nil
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
	dryRun := danteexec.DefaultExecMode == "dry-run"
	client := assets.NewClient(kube.NewRemote(sshClient, t.workflowConf.GetKubeConfig(r), dryRun), sshClient, dryRun)
	result, err := client.Prepare(context.Background(), assets.Request{
		WorkspaceDir: t.workflowConf.Global.WorkspaceDir, ChartArchive: t.conf.ChartArchive, ChartPath: t.conf.ChartPath,
		RegistryConfigFile: t.conf.RegistryConfigFile, ImagePullSecret: t.conf.ImagePullSecret, Namespaces: t.conf.Namespaces, TimeoutSeconds: t.conf.TimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.PrepareRmsStratumsimAssets = &result
	return r, nil
}
