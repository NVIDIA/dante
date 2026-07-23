// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_control_plane

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nvcf_control_plane/types"
	get_kube_config "github.com/nvidia/dante/src/dante/tasks/get_kube_config/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "destroy-nvcf-control-plane")
}

func TestInitTask_ValidConfig(t *testing.T) {
	testYaml := `
tasks:
  destroy-nvcf-control-plane:
    skip: false
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

func TestInitTask_SkipTrue(t *testing.T) {
	testYaml := `
tasks:
  destroy-nvcf-control-plane:
    skip: true
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Equal(t, task.GetName(), TaskName)
}

func TestInitTask_DefaultConfig(t *testing.T) {
	// Test with empty config - should use defaults
	testYaml := `
tasks:
  destroy-nvcf-control-plane: {}
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

func TestTask_Run_Skip(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: true,
		},
	}

	results := tasks.WorkflowResults{}
	newResults, err := task.Run(results)
	assert.NilError(t, err)
	// Results should be unchanged when skipped
	assert.DeepEqual(t, newResults, results)
	// DestroyNvcfControlPlane should NOT be set when skipped
	assert.Assert(t, newResults.DestroyNvcfControlPlane == nil, "DestroyNvcfControlPlane should be nil when skipped")
}

func TestTask_Run_ClusterDoesNotExist(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: false,
		},
	}

	results := tasks.WorkflowResults{
		GetKubeConfig: &get_kube_config.Result{
			ClusterExists: false,
		},
	}
	newResults, err := task.Run(results)
	assert.NilError(t, err)
	// DestroyNvcfControlPlane should be set (empty result) when cluster doesn't exist
	assert.Assert(t, newResults.DestroyNvcfControlPlane != nil, "DestroyNvcfControlPlane should be set when cluster doesn't exist")
}

// Helper function to create a config from YAML string
func createConfig(t *testing.T, yamlContent string) tasks.WorkflowConfig {
	tmp := t.TempDir()

	fp := filepath.Join(tmp, "test.yaml")
	err := os.WriteFile(fp, []byte(yamlContent), 0600)
	assert.NilError(t, err)

	conf, err := config.LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}
