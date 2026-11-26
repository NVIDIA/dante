// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_vmaas_vm_image

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/create_vmaas_vm_image/types"
	"gotest.tools/v3/assert"
)

func TestSkip(t *testing.T) {
	skip := true
	result, err := Task{conf: types.Config{Skip: &skip}}.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.CreateVmaasVmImage == nil)
}

func TestName(t *testing.T) { assert.Equal(t, Task{}.GetName(), TaskName) }
