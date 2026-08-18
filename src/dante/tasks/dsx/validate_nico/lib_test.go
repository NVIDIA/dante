// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestValidateNicoDryRunUsesSyntheticNamespaceData(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	task := Task{workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, result.ValidateNico.Passed)
	assert.Equal(t, len(result.ValidateNico.Namespaces), 5)
	assert.Equal(t, len(result.ValidateNico.Resources), len(defaultResourceChecks()))
	assert.Assert(t, len(result.ValidateNico.Resources) > 0)
	assert.Equal(t, result.ValidateNico.Resources[0].Component, "Core")
}
