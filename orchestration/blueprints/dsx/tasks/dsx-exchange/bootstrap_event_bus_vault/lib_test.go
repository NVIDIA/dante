// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package bootstrap_event_bus_vault

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/bootstrap_event_bus_vault/types"
	"gotest.tools/v3/assert"
)

func TestBootstrapEventBusVaultSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.BootstrapEventBusVault == nil)
}

func TestBootstrapEventBusVaultName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
