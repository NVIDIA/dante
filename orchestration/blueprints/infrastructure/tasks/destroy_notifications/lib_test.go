// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_notifications

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_notifications/types"
	get_kube_config "github.com/nvidia/dante/src/dante/tasks/get_kube_config/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "destroy-notifications")
}

func TestInitTask_ValidConfig(t *testing.T) {
	testYaml := `
tasks:
  destroy-notifications:
    skip: false
    namespace: "storage-api"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

func TestInitTask_SkipTrue(t *testing.T) {
	testYaml := `
tasks:
  destroy-notifications:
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
  destroy-notifications: {}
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
	// DestroyNotifications should NOT be set when skipped
	assert.Assert(t, newResults.DestroyNotifications == nil, "DestroyNotifications should be nil when skipped")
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
	// DestroyNotifications should be set (empty result) when cluster doesn't exist
	assert.Assert(t, newResults.DestroyNotifications != nil, "DestroyNotifications should be set when cluster doesn't exist")
}

func TestInitTask_CustomConfig(t *testing.T) {
	// Test a complete configuration with all customizable fields
	testYaml := `
tasks:
  destroy-notifications:
    namespace: "custom-namespace"
    rabbitmq_release_name: "custom-rabbitmq"
    event_aggregation_release_name: "custom-aggregation"
    event_consumer_release_name: "custom-consumer"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.Namespace, "custom-namespace")
	assert.Equal(t, taskImpl.conf.RabbitMQReleaseName, "custom-rabbitmq")
	assert.Equal(t, taskImpl.conf.EventAggregationReleaseName, "custom-aggregation")
	assert.Equal(t, taskImpl.conf.EventConsumerReleaseName, "custom-consumer")
}

func TestDefaultValues(t *testing.T) {
	// Test that default values are applied correctly
	// This also verifies that default release names match what deploy-notifications creates
	testYaml := `
tasks:
  destroy-notifications: {}
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)

	// Check default values
	assert.Equal(t, taskImpl.conf.Skip, false) // Default is skip=false for destroy
	assert.Equal(t, taskImpl.conf.Namespace, "storage-api")
	assert.Equal(t, taskImpl.conf.DeleteSecrets, true) // Default is to delete secrets

	// Release names should match the defaults in deploy-notifications
	// This is important for destroy to work correctly after deploy
	assert.Equal(t, taskImpl.conf.RabbitMQReleaseName, "rabbitmq")
	assert.Equal(t, taskImpl.conf.EventAggregationReleaseName, "storage-api-event-aggregation-service")
	assert.Equal(t, taskImpl.conf.EventConsumerReleaseName, "storage-api-event-consumer-service")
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
