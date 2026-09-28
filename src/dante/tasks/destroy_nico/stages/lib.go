// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stages shares results between the internal destroy-nico stages.
package stages

import (
	"github.com/nvidia/dante/src/dante/tasks"
	deploytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/types"
)

// Results accumulates teardown results and retains the deployment and workflow
// results needed to identify resources created earlier in the workflow.
type Results struct {
	types.Result
	Deploy   deploytypes.Result
	Workflow tasks.WorkflowResults
}
