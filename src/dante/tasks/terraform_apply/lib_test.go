// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package terraform_apply

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/terraform_apply/types"
	"gotest.tools/v3/assert"
)

func TestInitTask_ValidConfig(t *testing.T) {
	config := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformApply: types.Config{
				IACDirectory: "test_assets/terraform",
				TFVarsFile:   "test_assets/test-vars.tfvars",
			},
		},
	}

	task, err := InitTask(config)
	if err != nil {
		t.Errorf("Expected no error but got: %v", err)
	}
	if task == nil {
		t.Errorf("Expected task to be returned")
	}
}

func TestInitTask_MissingIACDirectory(t *testing.T) {
	config := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformApply: types.Config{
				TFVarsFile: "/path/to/vars.tfvars",
			},
		},
	}

	_, err := InitTask(config)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 2)
	assert.Equal(t, suggestions[0].Msg, "An iac_directory is required for task apply_terraform")
	assert.Equal(t, suggestions[1].Msg, "The given tfvars_file path (/path/to/vars.tfvars) does not exist")
}

func TestInitTask_MissingTFVarsFile(t *testing.T) {
	config := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformApply: types.Config{
				IACDirectory: "/path/to/iac",
			},
		},
	}

	_, err := InitTask(config)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 2)
	assert.Equal(t, suggestions[0].Msg, "An tfvars_file is required for task apply_terraform")
	assert.Equal(t, suggestions[1].Msg, "The given iac_directory (/path/to/iac) does not exist")
}

func TestTask_GetName(t *testing.T) {
	task := Task{}
	if got := task.GetName(); got != TaskName {
		t.Errorf("Task.GetName() = %v, want %v", got, TaskName)
	}
}

func TestTask_Run_Skip(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: true,
		},
	}

	results := tasks.WorkflowResults{}
	newResults, err := task.Run(results)
	if err != nil {
		t.Errorf("Expected no error when skipping task: %v", err)
	}
	if newResults != results {
		t.Errorf("Expected results to be unchanged when skipping")
	}
}
