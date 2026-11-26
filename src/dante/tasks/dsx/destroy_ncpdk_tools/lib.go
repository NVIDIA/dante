// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_tools

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_ncpdk_tools/types"
)

const (
	TaskName    = "destroy-ncpdk-tools"
	Description = "Removes what install-ncpdk-tools recorded: its host links and folders"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask checks the settings before any task of the workflow runs.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.DestroyNcpdkTools, workflowConf: c}
	if t.conf.Skip != nil && *t.conf.Skip {
		return t, nil
	}
	return t, ncpdk.ValidateToolsDestroy(t.conf.Dir)
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("destroy-ncpdk-tools skipped")
		return results, nil
	}
	if err := ncpdk.ValidateToolsDestroy(t.conf.Dir); err != nil {
		return results, err
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the NCPDK host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	client := ncpdk.NewClient(connection.Client)
	result, err := client.DestroyTools(context.Background(), t.conf.Dir)
	results.DestroyNcpdkTools = &result
	return results, err
}
