// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

import (
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	validate_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
	"gotest.tools/v3/assert"
)

func TestLifecycleDryRunUsesExistingTaskAndReadinessGate(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	power := false
	task := Task{
		conf: types.Config{
			ValidationMode: "lifecycle", EnvironmentType: "simulator", ExpectedMachineCount: 10,
			Capabilities: types.LifecycleCapabilities{Power: &power},
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	result, err := task.Run(tasks.WorkflowResults{ValidateNico: &validate_types.Result{Passed: true}})
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNicoApi != nil)
	assert.Assert(t, result.ValidateNicoApi.Lifecycle != nil)
	assert.Assert(t, result.ValidateNicoApi.Lifecycle.Passed)
	assert.Assert(t, result.ValidateNicoApi.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.MachineCount, 10)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Skipped[0].Operation, "power")
}

func TestLifecycleRequiresExactWorkloadReadiness(t *testing.T) {
	task := Task{conf: types.Config{ValidationMode: "lifecycle"}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "requires successful validate-nico")
}

func TestRejectsUnknownValidationMode(t *testing.T) {
	task := Task{conf: types.Config{ValidationMode: "unknown"}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "probe or lifecycle")
}
