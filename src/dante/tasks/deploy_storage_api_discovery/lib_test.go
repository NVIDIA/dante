// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_api_discovery

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/tasks"
	notify_types "github.com/nvidia/dante/src/dante/tasks/deploy_notifications/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_api_discovery/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestTaskName(t *testing.T) {
	assert.Equal(t, TaskName, "deploy-storage-api-discovery")
}

func TestTask_Run_RequiresArtifactCoordinates(t *testing.T) {
	_, err := (Task{conf: types.Config{Repo: "https://charts.example.com"}}).Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "chart is required")

	_, err = (Task{conf: types.Config{Chart: "example/discovery-service"}}).Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "repo is required")
}

func makeNotificationResult() *notify_types.Result {
	return &notify_types.Result{
		EventAggregationServiceGRPCHost: "event-aggregation-service.storage-api.svc.cluster.local",
		EventAggregationServiceGRPCPort: 50051,
		EventAggregationServiceRESTHost: "event-aggregation-service.storage-api.svc.cluster.local",
		EventAggregationServiceRESTPort: 8000,
		EventConsumerServiceGRPCHost:    "event-consumer-service.storage-api.svc.cluster.local",
		EventConsumerServiceGRPCPort:    50051,
		EventConsumerServiceRESTHost:    "event-consumer-service.storage-api.svc.cluster.local",
		EventConsumerServiceRESTPort:    8000,
	}
}

// TestAutoConfigureNotifications_WithDeployNotificationsResult verifies that
// when deploy-notifications produces results, the discovery task auto-enables
// notification services regardless of the initial value of Notifications.Enabled.
//
// Regression test: envconfig processes the default:"false" struct tag on
// Notifications.Enabled, setting *bool to &false instead of nil. The auto-
// configure must handle this by unconditionally enabling when results are present.
func TestAutoConfigureNotifications_WithDeployNotificationsResult(t *testing.T) {
	nr := makeNotificationResult()

	t.Run("enabled is nil", func(t *testing.T) {
		cfg := types.Config{Notifications: types.NotificationsDiscoveryConfig{Enabled: nil}}
		cfg = autoConfigureNotifications(cfg, nr)
		services := buildDiscoveryServices(cfg)
		assertContainsNotificationServices(t, services)
	})

	t.Run("enabled is false (envconfig default)", func(t *testing.T) {
		enabledFalse := false
		cfg := types.Config{Notifications: types.NotificationsDiscoveryConfig{Enabled: &enabledFalse}}
		cfg = autoConfigureNotifications(cfg, nr)
		services := buildDiscoveryServices(cfg)
		assertContainsNotificationServices(t, services)
	})

	t.Run("enabled is true (explicit)", func(t *testing.T) {
		enabledTrue := true
		cfg := types.Config{Notifications: types.NotificationsDiscoveryConfig{Enabled: &enabledTrue}}
		cfg = autoConfigureNotifications(cfg, nr)
		services := buildDiscoveryServices(cfg)
		assertContainsNotificationServices(t, services)
	})
}

// TestAutoConfigureNotifications_WithoutDeployNotificationsResult verifies that
// notification services are NOT added when deploy-notifications did not run.
func TestAutoConfigureNotifications_WithoutDeployNotificationsResult(t *testing.T) {
	t.Run("nil result", func(t *testing.T) {
		cfg := autoConfigureNotifications(types.Config{}, nil)
		services := buildDiscoveryServices(cfg)
		assertDoesNotContainNotificationServices(t, services)
	})

	t.Run("empty host in result", func(t *testing.T) {
		cfg := autoConfigureNotifications(types.Config{}, &notify_types.Result{})
		services := buildDiscoveryServices(cfg)
		assertDoesNotContainNotificationServices(t, services)
	})
}

// TestAutoConfigureNotifications_ViaConfigPipeline exercises the full config
// loading pipeline (YAML + envconfig + mergo) to verify that the default:"false"
// tag on Notifications.Enabled doesn't break auto-configure.
func TestAutoConfigureNotifications_ViaConfigPipeline(t *testing.T) {
	testYaml := `
tasks:
  deploy-storage-api-discovery:
    version: "2.3.2"
    ngc_repo_token: "test-token"
`
	c := createConfig(t, testYaml)

	task, err := InitTask(c)
	assert.NilError(t, err)

	taskImpl := task.(*Task)
	nr := makeNotificationResult()

	cfg := autoConfigureNotifications(taskImpl.conf, nr)
	services := buildDiscoveryServices(cfg)
	assertContainsNotificationServices(t, services)
}

// TestAutoConfigureNotifications_PopulatesServiceDetails verifies that auto-
// configure correctly populates all service entry fields from the result.
func TestAutoConfigureNotifications_PopulatesServiceDetails(t *testing.T) {
	nr := makeNotificationResult()
	cfg := autoConfigureNotifications(types.Config{}, nr)

	assert.Equal(t, cfg.Notifications.AggregationService.ID, "notification-aggregation-service")
	assert.Equal(t, cfg.Notifications.AggregationService.Name, "Notification Aggregation Service")
	assert.Equal(t, cfg.Notifications.AggregationService.Type, "notification-aggregation")
	assert.Equal(t, cfg.Notifications.AggregationService.GRPCHost, nr.EventAggregationServiceGRPCHost)
	assert.Equal(t, cfg.Notifications.AggregationService.GRPCPort, nr.EventAggregationServiceGRPCPort)
	assert.Equal(t, cfg.Notifications.AggregationService.RESTHost, nr.EventAggregationServiceRESTHost)
	assert.Equal(t, cfg.Notifications.AggregationService.RESTPort, nr.EventAggregationServiceRESTPort)

	assert.Equal(t, cfg.Notifications.ConsumerService.ID, "notification-consumer-service")
	assert.Equal(t, cfg.Notifications.ConsumerService.Name, "Notification Consumer Service")
	assert.Equal(t, cfg.Notifications.ConsumerService.Type, "notification-consumer")
	assert.Equal(t, cfg.Notifications.ConsumerService.GRPCHost, nr.EventConsumerServiceGRPCHost)
	assert.Equal(t, cfg.Notifications.ConsumerService.GRPCPort, nr.EventConsumerServiceGRPCPort)
	assert.Equal(t, cfg.Notifications.ConsumerService.RESTHost, nr.EventConsumerServiceRESTHost)
	assert.Equal(t, cfg.Notifications.ConsumerService.RESTPort, nr.EventConsumerServiceRESTPort)
}

func assertContainsNotificationServices(t *testing.T, services []map[string]any) {
	t.Helper()
	ids := serviceIDs(services)
	assert.Assert(t, len(services) == 3,
		"Expected 3 services (storage + aggregation + consumer), got %d: %v", len(services), ids)
	assert.Equal(t, ids[0], "storage-service")
	assert.Equal(t, ids[1], "notification-aggregation-service")
	assert.Equal(t, ids[2], "notification-consumer-service")
}

func assertDoesNotContainNotificationServices(t *testing.T, services []map[string]any) {
	t.Helper()
	assert.Assert(t, len(services) == 1,
		"Expected only storage-service, got %d services: %v", len(services), serviceIDs(services))
	assert.Equal(t, services[0]["id"], "storage-service")
}

func serviceIDs(services []map[string]any) []string {
	ids := make([]string, 0, len(services))
	for _, s := range services {
		ids = append(ids, s["id"].(string))
	}
	return ids
}

func createConfig(t *testing.T, yamlContent string) tasks.WorkflowConfig {
	tmp := t.TempDir()
	fp := filepath.Join(tmp, "test.yaml")
	err := os.WriteFile(fp, []byte(yamlContent), 0600)
	assert.NilError(t, err)

	conf, err := config.LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}
