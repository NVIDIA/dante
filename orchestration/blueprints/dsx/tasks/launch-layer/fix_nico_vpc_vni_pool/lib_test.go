// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package fix_nico_vpc_vni_pool

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/fix_nico_vpc_vni_pool/types"
	"gotest.tools/v3/assert"
)

func TestFixNicoVpcVniPoolSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.FixNicoVpcVniPool == nil)
}

func TestFixNicoVpcVniPoolName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}
