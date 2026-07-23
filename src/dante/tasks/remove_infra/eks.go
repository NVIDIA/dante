// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package remove_infra

import (
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) removeEKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// TODO: Implement EKS-specific cleanup if needed
	return r, nil
}
