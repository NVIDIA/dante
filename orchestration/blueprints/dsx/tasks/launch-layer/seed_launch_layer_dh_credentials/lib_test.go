// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_launch_layer_dh_credentials

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/seed_launch_layer_dh_credentials/types"
	"gotest.tools/v3/assert"
)

func TestSeedLaunchLayerDhCredentialsSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.SeedLaunchLayerDhCredentials == nil)
}

func TestSeedLaunchLayerDhCredentialsName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
