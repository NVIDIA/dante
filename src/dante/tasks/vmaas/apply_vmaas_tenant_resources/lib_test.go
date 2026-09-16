// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_vmaas_tenant_resources

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/apply_vmaas_tenant_resources/types"
	"gotest.tools/v3/assert"
)

func TestSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.ApplyVmaasTenantResources == nil)
}

func TestName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
