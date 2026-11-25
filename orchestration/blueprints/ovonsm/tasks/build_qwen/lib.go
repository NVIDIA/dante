// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_qwen

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/qwen"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/build_qwen/types"
)

const (
	TaskName    = "build-qwen"
	Description = "Prepares pinned vLLM and Qwen model weights on the SSH host"
)

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.BuildQwen, workflow: conf}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return results, nil
	}
	req := qwen.Request{Operation: "build", StateDir: t.conf.StateDir, Instance: t.conf.Instance, TimeoutSeconds: t.conf.TimeoutSeconds, Image: t.conf.Image, Model: t.conf.Model, Revision: t.conf.Revision, CacheDir: t.conf.CacheDir}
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
	results.BuildQwen = &result
	return results, err
}
