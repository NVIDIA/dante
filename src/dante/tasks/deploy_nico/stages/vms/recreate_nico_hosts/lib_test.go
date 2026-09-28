// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recreate_nico_hosts

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/recreate_nico_hosts/types"
	"gotest.tools/v3/assert"
)

func TestSkip(t *testing.T) {
	skip := true
	task := stage{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result := &stages.Results{}
	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.RecreateNicoHosts == nil)
}

func TestRequiresWorkingDirectory(t *testing.T) {
	err := stage{workflowConf: tasks.WorkflowConfig{}}.run(&stages.Results{})
	assert.ErrorContains(t, err, "working_directory")
}
