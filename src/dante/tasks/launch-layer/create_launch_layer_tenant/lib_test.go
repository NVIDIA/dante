// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_launch_layer_tenant

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/create_launch_layer_tenant/types"
	"gotest.tools/v3/assert"
)

func TestCreateLaunchLayerTenantSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.CreateLaunchLayerTenant == nil)
}

func TestCreateLaunchLayerTenantName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
