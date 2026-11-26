// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_notifications

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_notifications/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "deploy-notifications")
}

func TestInitTask_ValidConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    namespace: "storage-api"
    ngc_repo_token: "test-token"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

func TestInitTask_EnabledFalse(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: false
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
  deploy-notifications: {}
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)
	assert.Assert(t, task != nil, "Expected task to be returned")
}

func TestTask_Run_NotEnabled(t *testing.T) {
	// Test with Enabled = nil (default behavior - should skip)
	task := Task{
		conf: types.Config{
			Enabled: nil,
		},
	}

	results := tasks.WorkflowResults{}
	newResults, err := task.Run(results)
	assert.NilError(t, err)
	assert.Assert(t, newResults.DeployNotifications == nil, "Expected no result when task is not enabled")

	// Test with Enabled = false (explicit disable - should skip)
	enabledFalse := false
	task2 := Task{
		conf: types.Config{
			Enabled: &enabledFalse,
		},
	}

	newResults2, err := task2.Run(results)
	assert.NilError(t, err)
	assert.Assert(t, newResults2.DeployNotifications == nil, "Expected no result when task is explicitly disabled")
}

func TestTask_Run_RequiresArtifactCoordinates(t *testing.T) {
	enabled := true
	base := types.Config{
		Enabled: &enabled,
		Repo:    "https://charts.example.com",
		RabbitMQ: types.RabbitMQConfig{
			Chart:                 "example/rabbitmq",
			ImageRepositoryPrefix: "example/images",
			Password:              "password",
			ErlangCookie:          "cookie",
		},
		EventAggregation: types.EventAggregationConfig{Chart: "example/event-aggregation"},
		EventConsumer:    types.EventConsumerConfig{Chart: "example/event-consumer"},
	}

	tests := []struct {
		name      string
		mutate    func(*types.Config)
		wantError string
	}{
		{"repo", func(cfg *types.Config) { cfg.Repo = "" }, "repo is required"},
		{"rabbitmq chart", func(cfg *types.Config) { cfg.RabbitMQ.Chart = "" }, "rabbitmq.chart is required"},
		{"event aggregation chart", func(cfg *types.Config) { cfg.EventAggregation.Chart = "" }, "event_aggregation.chart is required"},
		{"event consumer chart", func(cfg *types.Config) { cfg.EventConsumer.Chart = "" }, "event_consumer.chart is required"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := base
			test.mutate(&cfg)
			_, err := (Task{conf: cfg}).Run(tasks.WorkflowResults{})
			assert.ErrorContains(t, err, test.wantError)
		})
	}
}

func TestInitTask_CustomNamespace(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    namespace: "custom-namespace"
    ngc_repo_token: "test-token"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	// Cast to access internal config
	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.Namespace, "custom-namespace")
}

func TestInitTask_CustomRabbitMQConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    ngc_repo_token: "test-token"
    rabbitmq:
      chart_version: "100.0.0"
      image_tag: "5.0.0-custom"
      username: "custom-user"
      password: "custom-pass"
      erlang_cookie: "custom-cookie"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.RabbitMQ.ChartVersion, "100.0.0")
	assert.Equal(t, taskImpl.conf.RabbitMQ.ImageTag, "5.0.0-custom")
	assert.Equal(t, taskImpl.conf.RabbitMQ.Username, "custom-user")
	assert.Equal(t, taskImpl.conf.RabbitMQ.Password, "custom-pass")
	assert.Equal(t, taskImpl.conf.RabbitMQ.ErlangCookie, "custom-cookie")
}

func TestInitTask_CustomEventAggregationConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    ngc_repo_token: "test-token"
    event_aggregation:
      chart_version: "2.0.0"
      grpc_port: 60051
      rest_port: 9000
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.EventAggregation.ChartVersion, "2.0.0")
	assert.Equal(t, taskImpl.conf.EventAggregation.GRPCPort, 60051)
	assert.Equal(t, taskImpl.conf.EventAggregation.RESTPort, 9000)
}

func TestInitTask_CustomEventConsumerConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    ngc_repo_token: "test-token"
    event_consumer:
      chart_version: "2.5.0"
      grpc_port: 70051
      rest_port: 10000
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.EventConsumer.ChartVersion, "2.5.0")
	assert.Equal(t, taskImpl.conf.EventConsumer.GRPCPort, 70051)
	assert.Equal(t, taskImpl.conf.EventConsumer.RESTPort, 10000)
}

func TestInitTask_RegistrySecretConfig(t *testing.T) {
	testYaml := `
tasks:
  deploy-notifications:
    enabled: true
    ngc_repo_token: "test-token"
    registry_secret:
      enabled: true
      name: "custom-regcred"
      server: "custom.registry.io"
      username: "custom-user"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	assert.Equal(t, taskImpl.conf.RegistrySecret.Enabled, true)
	assert.Equal(t, taskImpl.conf.RegistrySecret.Name, "custom-regcred")
	assert.Equal(t, taskImpl.conf.RegistrySecret.Server, "custom.registry.io")
	assert.Equal(t, taskImpl.conf.RegistrySecret.Username, "custom-user")
}

func TestRabbitMQURIConstruction(t *testing.T) {
	// Test the RabbitMQ URI construction logic used in deployment
	cfg := types.Config{
		Namespace: "test-namespace",
		RabbitMQ: types.RabbitMQConfig{
			Username: "testuser",
			Password: "testpass",
		},
	}

	expectedURI := fmt.Sprintf("amqp://%s:%s@rabbitmq.%s.svc.cluster.local:5672/",
		cfg.RabbitMQ.Username, cfg.RabbitMQ.Password, cfg.Namespace)

	assert.Equal(t, expectedURI, "amqp://testuser:testpass@rabbitmq.test-namespace.svc.cluster.local:5672/")
}

func TestResultConstruction(t *testing.T) {
	// Test the result construction logic
	cfg := types.Config{
		Namespace: "storage-api",
		EventAggregation: types.EventAggregationConfig{
			GRPCPort: 50051,
			RESTPort: 8000,
		},
		EventConsumer: types.EventConsumerConfig{
			GRPCPort: 50051,
			RESTPort: 8000,
		},
	}

	result := &types.Result{
		RabbitMQHost:                    fmt.Sprintf("rabbitmq.%s.svc.cluster.local", cfg.Namespace),
		RabbitMQPort:                    5672,
		EventAggregationServiceGRPCHost: fmt.Sprintf("event-aggregation-service.%s.svc.cluster.local", cfg.Namespace),
		EventAggregationServiceGRPCPort: cfg.EventAggregation.GRPCPort,
		EventAggregationServiceRESTHost: fmt.Sprintf("event-aggregation-service.%s.svc.cluster.local", cfg.Namespace),
		EventAggregationServiceRESTPort: cfg.EventAggregation.RESTPort,
		EventConsumerServiceGRPCHost:    fmt.Sprintf("event-consumer-service.%s.svc.cluster.local", cfg.Namespace),
		EventConsumerServiceGRPCPort:    cfg.EventConsumer.GRPCPort,
		EventConsumerServiceRESTHost:    fmt.Sprintf("event-consumer-service.%s.svc.cluster.local", cfg.Namespace),
		EventConsumerServiceRESTPort:    cfg.EventConsumer.RESTPort,
	}

	assert.Equal(t, result.RabbitMQHost, "rabbitmq.storage-api.svc.cluster.local")
	assert.Equal(t, result.RabbitMQPort, 5672)
	assert.Equal(t, result.EventAggregationServiceGRPCHost, "event-aggregation-service.storage-api.svc.cluster.local")
	assert.Equal(t, result.EventAggregationServiceGRPCPort, 50051)
	assert.Equal(t, result.EventConsumerServiceGRPCHost, "event-consumer-service.storage-api.svc.cluster.local")
	assert.Equal(t, result.EventConsumerServiceGRPCPort, 50051)
}

func TestDefaultValues(t *testing.T) {
	// Test that default values are applied correctly
	testYaml := `
tasks:
  deploy-notifications:
    ngc_repo_token: "test-token"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)

	// Check default values for string/int fields
	assert.Equal(t, taskImpl.conf.Namespace, "storage-api")
	assert.Equal(t, taskImpl.conf.Repo, "")

	// RabbitMQ defaults
	assert.Equal(t, taskImpl.conf.RabbitMQ.ChartVersion, "99.3.0")
	assert.Equal(t, taskImpl.conf.RabbitMQ.ImageTag, "4.1.3-debian-12-r1")
	assert.Equal(t, taskImpl.conf.RabbitMQ.ReleaseName, "rabbitmq")
	assert.Equal(t, taskImpl.conf.RabbitMQ.Username, "admin")

	// Event aggregation defaults (chart_version defaults to empty = latest)
	assert.Equal(t, taskImpl.conf.EventAggregation.ChartVersion, "")
	assert.Equal(t, taskImpl.conf.EventAggregation.GRPCPort, 50051)
	assert.Equal(t, taskImpl.conf.EventAggregation.RESTPort, 8000)

	// Event consumer defaults (chart_version defaults to empty = latest)
	assert.Equal(t, taskImpl.conf.EventConsumer.ChartVersion, "")
	assert.Equal(t, taskImpl.conf.EventConsumer.GRPCPort, 50051)
	assert.Equal(t, taskImpl.conf.EventConsumer.RESTPort, 8000)

	// Registry secret defaults (string fields)
	assert.Equal(t, taskImpl.conf.RegistrySecret.Name, "regcred")
	assert.Equal(t, taskImpl.conf.RegistrySecret.Server, "nvcr.io")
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
