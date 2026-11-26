// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_gateway_routes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTask_Run_Skip(t *testing.T) {
	testYaml := `
tasks:
  deploy-nvcf-gateway-routes:
    skip: true
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	results := tasks.WorkflowResults{}
	newResults, err := task.Run(results)
	assert.NilError(t, err)
	assert.Assert(t, newResults.DeployNvcfGatewayRoutes == nil, "Expected no result when task is skipped")
}

func TestInitTask_ValidConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-nvcf-gateway-routes: {}
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

// Helper function to create a config from YAML string
func createConfig(t *testing.T, yamlContent string) tasks.WorkflowConfig {
	tmp, err := os.MkdirTemp("/tmp", "dante-test-*")
	assert.NilError(t, err)
	defer os.RemoveAll(tmp)

	fp := filepath.Join(tmp, "test.yaml")
	err = os.WriteFile(fp, []byte(yamlContent), 0600)
	assert.NilError(t, err)

	conf, err := config.LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}
