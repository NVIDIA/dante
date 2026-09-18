// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_host_qemu

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/install_vmaas_host_qemu/types"
	"gotest.tools/v3/assert"
)

func TestSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.InstallVmaasHostQemu == nil)
}

func TestName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
