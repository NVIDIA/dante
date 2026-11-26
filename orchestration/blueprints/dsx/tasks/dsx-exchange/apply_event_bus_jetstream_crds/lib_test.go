// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_event_bus_jetstream_crds

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/apply_event_bus_jetstream_crds/types"
	"gotest.tools/v3/assert"
)

func TestApplyEventBusJetstreamCrdsSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.ApplyEventBusJetstreamCrds == nil)
}

func TestApplyEventBusJetstreamCrdsName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
