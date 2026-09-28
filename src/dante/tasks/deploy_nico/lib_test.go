// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
)

func boolPtr(value bool) *bool { return &value }

func workflowConfig(conf types.Config, control map[string]tasks.TaskControlConfig) tasks.WorkflowConfig {
	c := tasks.WorkflowConfig{TasksControlConfig: control}
	c.Tasks.DeployNico = conf
	return c
}

func TestInitTaskRejectsWorkflowControlsThatCanReplayMachineFlowMutations(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
	for name, control := range map[string]tasks.TaskControlConfig{
		"outer retries":       {MaxRetries: 2, MinSuccesses: 1},
		"multiple executions": {MaxRetries: 1, MinSuccesses: 1, NumExecutions: 2},
		"multiple successes":  {MaxRetries: 1, MinSuccesses: 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := InitTask(workflowConfig(conf, map[string]tasks.TaskControlConfig{TaskName: control}))
			assert.ErrorContains(t, err, "non-idempotent")
		})
	}
}

func TestInitTaskAcceptsSingleAttemptControls(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(true)}
	_, err := InitTask(workflowConfig(conf, map[string]tasks.TaskControlConfig{
		TaskName: {MaxRetries: 1, MinSuccesses: 1},
	}))
	assert.NilError(t, err)
}

func TestInitTaskAllowsRetriesWithoutMachineFlow(t *testing.T) {
	control := map[string]tasks.TaskControlConfig{TaskName: {MaxRetries: 3, MinSuccesses: 1}}
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}
	_, err := InitTask(workflowConfig(conf, control))
	assert.NilError(t, err)

	conf.VMLifecycle = boolPtr(true)
	conf.ExerciseNicoMachineFlow.Skip = boolPtr(true)
	_, err = InitTask(workflowConfig(conf, control))
	assert.NilError(t, err)
}

func TestInitTaskRejectsUnknownClusterBackend(t *testing.T) {
	_, err := InitTask(workflowConfig(types.Config{ClusterBackend: "kind"}, nil))
	assert.ErrorContains(t, err, "cluster_backend")
}

func TestInitTaskRequiresVMLifecycleForRecreateHosts(t *testing.T) {
	conf := types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false), RecreateHosts: boolPtr(true)}
	_, err := InitTask(workflowConfig(conf, nil))
	assert.ErrorContains(t, err, "recreate_hosts")
}
