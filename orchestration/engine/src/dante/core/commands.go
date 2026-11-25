// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"github.com/nvidia/dante/src/dante/tasks"
)

type CommandTag string

const (
	CommandTagRunWorkflow    = "run-workflow"
	CommandTagReRunWithTasks = "rerun-workflow-with-tasks"
)

type WorkflowEngineCommand struct {
	Tag CommandTag

	// RunWorkflow Args
	WorkflowConfig tasks.WorkflowConfig
	// Which workflow in WorkflowConfig to execute
	Workflow string

	// ReRunWithTasks Args
	Tasks []string
}

type WorkflowEngineResults struct {
	Err     error
	Results tasks.WorkflowResults
}
