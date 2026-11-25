// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_storage_api_discovery

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_storage_api_discovery/types"
)

const (
	TaskName    = "destroy-storage-api-discovery"
	Description = "Destroys storage API discovery Helm release"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-storage-api-discovery")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyStorageApiDiscovery,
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
		log.Notice("skipping storage-api-discovery destroy step")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-storage-api-discovery")
		return r, nil
	}

	// Defaults align with deploy-storage-api-discovery
	if cfg.Name == "" {
		cfg.Name = "storage-api-discovery-service"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "storage-api"
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	log.Notice("Uninstalling Helm release", "name", cfg.Name, "namespace", cfg.Namespace)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.Name,
		Namespace: cfg.Namespace,
	}); err != nil {
		// Ignore "not found" errors for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "name", cfg.Name, "namespace", cfg.Namespace)
		} else {
			return r, fmt.Errorf("failed to uninstall storage-api-discovery release: %w", err)
		}
	}

	r.DestroyStorageApiDiscovery = &types.Result{}
	return r, nil
}
