// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_rms/types"
)

const (
	TaskName    = "destroy-rms"
	Description = "Removes the RMS Deployment, Service, and ConfigMap from MicroK8s"
)

// Task removes only the named RMS Kubernetes resources.
type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.DestroyRms, workflowConf: conf}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("destroy-rms skipped")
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
	result, err := rms_deploy.NewClient(connection.Client).Destroy(context.Background(), rms_deploy.DestroyRequest{
		Namespace: t.conf.Namespace, DeploymentName: t.conf.DeploymentName,
	})
	results.DestroyRms = &types.Result{
		Executed: result.Executed, Destroyed: result.Destroyed,
		Namespace: result.Namespace, DeploymentName: result.DeploymentName,
	}
	return results, err
}
