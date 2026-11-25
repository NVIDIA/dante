// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package generate_event_bus_nkeys

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/generate_event_bus_nkeys/types"
	"gotest.tools/v3/assert"
)

func TestGenerateEventBusNkeysSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.GenerateEventBusNkeys == nil)
}

func TestGenerateEventBusNkeysName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
