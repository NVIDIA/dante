// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stages shares results between the internal deploy-nico stages.
package stages

import (
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
)

// Results accumulates this deployment's stage results and retains results from
// other workflow tasks for stages that depend on them.
type Results struct {
	types.Result
	Workflow tasks.WorkflowResults
}
