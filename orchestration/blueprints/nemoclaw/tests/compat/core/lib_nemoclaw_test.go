// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
	"testing"
)

func TestExecuteTasksAppliesWorkflowInvocationConfigOverrides(t *testing.T) {
	taskName := "deploy-nemoclaw"
	previousInit, hadPreviousInit := initFuncNames[taskName]
	seenProviders := []string{}
	initFuncNames[taskName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		seenProviders = append(seenProviders, conf.Tasks.DeployNemoclaw.InferenceProvider)
		return preinitVisibleTask{name: taskName}, nil
	}
	defer func() {
		if hadPreviousInit {
			initFuncNames[taskName] = previousInit
		} else {
			delete(initFuncNames, taskName)
		}
	}()

	exitOnSuggestion := false
	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{
					Name: taskName,
					Config: map[string]any{
						"inference_provider": "ollama",
					},
				},
				{
					Name: taskName,
					Config: map[string]any{
						"inference_provider": "vllm",
					},
				},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, seenProviders, []string{"ollama", "vllm"})
}
