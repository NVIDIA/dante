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
	Description = "Uninstalls the owned RMS Helm release without hooks and retains persistent data"
)

// Task removes only the named, DANTE-owned RMS Helm release.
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
	// With no explicit remote path, use MicroK8s' own credentials instead of
	// reusing a controller-local kubeconfig returned by GetKubeConfig.
	result, err := rms_deploy.NewClient(connection.Client, t.workflowConf.K8s.KubeConfigPath).Destroy(context.Background(), rms_deploy.DestroyRequest{
		Namespace: t.conf.Namespace, Release: t.conf.Release, NICoNamespace: t.conf.NICoNamespace,
		ClientsDetached:      t.conf.ClientsDetached != nil && *t.conf.ClientsDetached,
		SkipIfMicroK8sAbsent: t.conf.SkipIfMicroK8sAbsent != nil && *t.conf.SkipIfMicroK8sAbsent,
		WaitTimeoutSeconds:   t.conf.WaitTimeoutSeconds,
	})
	results.DestroyRms = &result
	return results, err
}
