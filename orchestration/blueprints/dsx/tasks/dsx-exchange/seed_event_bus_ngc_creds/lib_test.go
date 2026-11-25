// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_event_bus_ngc_creds

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/seed_event_bus_ngc_creds/types"
	"gotest.tools/v3/assert"
)

func TestSeedEventBusNgcCredsSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.SeedEventBusNgcCreds == nil)
}

func TestSeedEventBusNgcCredsRequiresAPIKey(t *testing.T) {
	task := Task{conf: types.Config{}, workflowConf: tasks.WorkflowConfig{}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "ngc.api_key")
}

func TestSeedEventBusNgcCredsName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
