// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package terraform_destroy

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/terraform_destroy/types"
)

func TestInitTask_SkipTrue(t *testing.T) {
	// Test with skip enabled
	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip: true,
			},
		},
	}

	task, err := InitTask(conf)
	assert.NilError(t, err)
	assert.Equal(t, task.GetName(), TaskName)
}

func TestInitTask_SkipFalse_ValidConfig(t *testing.T) {
	// Create temporary test files for valid configuration
	tempDir := t.TempDir()
	iacDir := filepath.Join(tempDir, "iac")
	tfvarsFile := filepath.Join(tempDir, "test.tfvars")

	// Create the IAC directory
	err := os.MkdirAll(iacDir, 0755)
	assert.NilError(t, err)

	// Create a test tfvars file
	err = os.WriteFile(tfvarsFile, []byte("test_var = \"test_value\""), 0644)
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip:         false,
				IACDirectory: iacDir,
				TFVarsFile:   tfvarsFile,
			},
		},
	}

	task, err := InitTask(conf)
	assert.NilError(t, err)
	assert.Equal(t, task.GetName(), TaskName)
}

func TestInitTask_SkipFalse_MissingIACDirectory(t *testing.T) {
	tempDir := t.TempDir()
	tfvarsFile := filepath.Join(tempDir, "test.tfvars")

	// Create a test tfvars file
	err := os.WriteFile(tfvarsFile, []byte("test_var = \"test_value\""), 0644)
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip:         false,
				IACDirectory: "/nonexistent/path",
				TFVarsFile:   tfvarsFile,
			},
		},
	}

	log.TestResetSuggestions()
	_, err = InitTask(conf)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 1)
	assert.Equal(t, suggestions[0].Msg, "The given iac_directory (/nonexistent/path) does not exist")
}

func TestInitTask_SkipFalse_MissingTFVarsFile(t *testing.T) {
	tempDir := t.TempDir()
	iacDir := filepath.Join(tempDir, "iac")

	// Create the IAC directory
	err := os.MkdirAll(iacDir, 0755)
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip:         false,
				IACDirectory: iacDir,
				TFVarsFile:   "/nonexistent/path/test.tfvars",
			},
		},
	}

	log.TestResetSuggestions()
	_, err = InitTask(conf)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 1)
	assert.Equal(t, suggestions[0].Msg, "The given tfvars_file path (/nonexistent/path/test.tfvars) does not exist")
}

func TestInitTask_SkipFalse_EmptyIACDirectory(t *testing.T) {
	tempDir := t.TempDir()
	tfvarsFile := filepath.Join(tempDir, "test.tfvars")

	// Create a test tfvars file
	err := os.WriteFile(tfvarsFile, []byte("test_var = \"test_value\""), 0644)
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip:         false,
				IACDirectory: "",
				TFVarsFile:   tfvarsFile,
			},
		},
	}

	log.TestResetSuggestions()
	_, err = InitTask(conf)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 1)
	assert.Equal(t, suggestions[0].Msg, "An iac_directory is required for task apply_terraform")
}

func TestInitTask_SkipFalse_EmptyTFVarsFile(t *testing.T) {
	tempDir := t.TempDir()
	iacDir := filepath.Join(tempDir, "iac")

	// Create the IAC directory
	err := os.MkdirAll(iacDir, 0755)
	assert.NilError(t, err)

	conf := tasks.WorkflowConfig{
		Tasks: tasks.TasksConfig{
			TerraformDestroy: types.Config{
				Skip:         false,
				IACDirectory: iacDir,
				TFVarsFile:   "",
			},
		},
	}

	log.TestResetSuggestions()
	_, err = InitTask(conf)
	assert.NilError(t, err)
	defer log.TestResetSuggestions()
	suggestions := log.LoadSuggestions()
	assert.Equal(t, len(suggestions), 1)
	assert.Equal(t, suggestions[0].Msg, "An tfvars_file is required for task apply_terraform")
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "terraform-destroy")
}
