// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_qwen

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/qwen"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_qwen/types"
)

const (
	TaskName    = "destroy-qwen"
	Description = "Removes the owned Qwen registration and serving container"
)

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.DestroyQwen, workflow: conf}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return results, nil
	}
	req := qwen.Request{Operation: "destroy", StateDir: t.conf.StateDir, Instance: t.conf.Instance, TimeoutSeconds: t.conf.TimeoutSeconds, Namespace: t.conf.Namespace, Confirm: t.conf.Confirm != nil && *t.conf.Confirm}
	if err := qwen.Validate(req); err != nil {
		return results, err
	}
	connection, err := dantessh.ConnectWithFallback(dantessh.ConnectWithFallbackRequest{Base: t.workflow.SSH, WorkspaceDir: t.workflow.Global.WorkspaceDir})
	if err != nil {
		return results, fmt.Errorf("connect to Qwen host: %w", err)
	}
	defer dantessh.CloseClient(connection.Client)
	if err := dantessh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := qwen.NewClient(connection.Client).Run(req)
	results.DestroyQwen = &result
	return results, err
}
