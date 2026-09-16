// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_csc_db_credentials

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/seed_csc_db_credentials/types"
	"gotest.tools/v3/assert"
)

func TestSeedCscDbCredentialsSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.SeedCscDbCredentials == nil)
}

func TestSeedCscDbCredentialsName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
