// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_notifications

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_notifications/types"
)

const (
	TaskName = "destroy-notifications"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-notifications")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyNotifications,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping notifications destroy step")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-notifications")
		r.DestroyNotifications = &types.Result{}
		return r, nil
	}

	// Create helm and kubectl clients
	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Uninstall in reverse order of deployment

	// 1. Uninstall event-consumer-service
	log.Notice("Uninstalling event-consumer-service", "release", cfg.EventConsumerReleaseName)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.EventConsumerReleaseName,
		Namespace: cfg.Namespace,
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "release", cfg.EventConsumerReleaseName)
		} else {
			return r, fmt.Errorf("failed to uninstall event-consumer-service release: %w", err)
		}
	} else {
		log.Notice("OK: Uninstalled event-consumer-service")
	}

	// 2. Uninstall event-aggregation-service
	log.Notice("Uninstalling event-aggregation-service", "release", cfg.EventAggregationReleaseName)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.EventAggregationReleaseName,
		Namespace: cfg.Namespace,
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "release", cfg.EventAggregationReleaseName)
		} else {
			return r, fmt.Errorf("failed to uninstall event-aggregation-service release: %w", err)
		}
	} else {
		log.Notice("OK: Uninstalled event-aggregation-service")
	}

	// 3. Delete secrets if configured
	if cfg.DeleteSecrets {
		secrets := []string{"event-aggregation-env", "event-consumer-env"}
		for _, secret := range secrets {
			log.Notice("Deleting secret", "name", secret)
			if _, _, err := k.Exec("delete", "secret", secret, "-n", cfg.Namespace, "--ignore-not-found"); err != nil {
				log.Warn("Failed to delete secret", "name", secret, "error", err)
			} else {
				log.Notice("OK: Deleted secret", "name", secret)
			}
		}
	}

	// 4. Uninstall RabbitMQ (last, since services depend on it)
	log.Notice("Uninstalling RabbitMQ", "release", cfg.RabbitMQReleaseName)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.RabbitMQReleaseName,
		Namespace: cfg.Namespace,
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "release", cfg.RabbitMQReleaseName)
		} else {
			return r, fmt.Errorf("failed to uninstall RabbitMQ release: %w", err)
		}
	} else {
		log.Notice("OK: Uninstalled RabbitMQ")
	}

	log.Notice("OK: Notification services destroyed")
	r.DestroyNotifications = &types.Result{}
	return r, nil
}
