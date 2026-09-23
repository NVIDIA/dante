// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
)

const (
	TaskName    = "deploy-rms"
	Description = "Clones RMS, builds and publishes its image, and deploys it to MicroK8s"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: c.Tasks.DeployRms, workflowConf: c}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-rms skipped")
		return results, nil
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to RMS MicroK8s host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := rms_deploy.NewClient(connection.Client).Deploy(context.Background(), rms_deploy.Request{
		Repository: t.conf.Repository, Revision: t.conf.Revision,
		SourcePath: t.conf.SourcePath, Namespace: t.conf.Namespace,
		DeploymentName: t.conf.DeploymentName,
	})
	results.DeployRms = &types.Result{
		Executed: result.Executed, Repository: result.Repository,
		Revision: result.Revision, SourcePath: result.SourcePath,
		Image: result.Image, Namespace: result.Namespace,
		DeploymentName: result.DeploymentName,
	}
	return results, err
}
