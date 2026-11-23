// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_local_identity

import (
	"context"
	"fmt"

	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_local_identity/types"
)

const (
	TaskName    = "destroy-local-identity"
	Description = "Removes the lab OpenBao and Keycloak that deploy-local-identity runs, and optionally their data"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask checks data_dir before any task of the workflow runs.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.DestroyLocalIdentity, workflowConf: c}
	if t.conf.Skip != nil && *t.conf.Skip {
		return t, nil
	}
	return t, local_identity.ValidateDestroyRequest(local_identity.DestroyRequest{DataDir: t.conf.DataDir})
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("destroy-local-identity skipped")
		return results, nil
	}
	req := local_identity.DestroyRequest{DataDir: t.conf.DataDir, Purge: t.conf.Purge != nil && *t.conf.Purge}
	if err := local_identity.ValidateDestroyRequest(req); err != nil {
		return results, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result, err := local_identity.Client{DryRun: true}.Destroy(context.Background(), req)
		results.DestroyLocalIdentity = &result
		return results, err
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the local identity host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := local_identity.NewClient(connection.Client).Destroy(context.Background(), req)
	results.DestroyLocalIdentity = &result
	return results, err
}
