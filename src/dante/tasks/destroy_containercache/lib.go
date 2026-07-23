// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_containercache

import (
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_containercache/types"
)

const (
	TaskName    = "destroy-containercache"
	Description = "Destroys containercache Helm release and PVCs"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-containercache")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyContainercache,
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
		log.Notice("skipping containercache destroy step")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-containercache")
		return r, nil
	}

	// Defaults align with deploy-containercache
	if cfg.Name == "" {
		cfg.Name = "containercache"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "container-caching"
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	log.Notice("Uninstalling Helm release", "name", cfg.Name, "namespace", cfg.Namespace)
	if err := h.Uninstall(helm.UninstallRequest{
		Name:      cfg.Name,
		Namespace: cfg.Namespace,
	}); err != nil {
		// Ignore "not found" errors for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Helm release not found; skipping uninstall", "name", cfg.Name, "namespace", cfg.Namespace)
		} else {
			return r, fmt.Errorf("failed to uninstall containercache release: %w", err)
		}
	}

	// Delete all PVCs in the namespace after uninstall to ensure cleanup
	if err := k.DeletePVCsInNamespace(kubectl.DeletePVCsInNamespaceRequest{Namespace: cfg.Namespace}); err != nil {
		// Ignore namespace not found or zero resources for idempotency
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			log.Notice("Namespace or PVCs not found; skipping PVC deletion", "namespace", cfg.Namespace)
		} else {
			return r, fmt.Errorf("failed to delete PVCs in namespace %s: %w", cfg.Namespace, err)
		}
	}

	// Verify PVCs are removed in the namespace
	if err := waitForPVCRemoval(k, cfg.Namespace, 300, 5); err != nil {
		return r, err
	}

	return r, nil
}

// waitForPVCRemoval waits until there are no PVCs remaining in the given namespace.
func waitForPVCRemoval(k kubectl.Client, namespace string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	poll := time.Duration(pollIntervalSeconds) * time.Second

	for {
		resp, err := k.GetResources(kubectl.GetResourcesRequest{Name: "pvc", Namespace: namespace})
		if err != nil {
			// If namespace is gone or not found, treat as success for idempotency
			if strings.Contains(strings.ToLower(err.Error()), "not found") {
				log.Notice("Namespace not found; assuming no PVCs remain", "namespace", namespace)
				return nil
			}
			return fmt.Errorf("failed to list pvc in namespace %s: %w", namespace, err)
		}
		if len(resp.Items) == 0 {
			log.Notice("No PVCs remain", "namespace", namespace)
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("PVCs not removed from namespace %s within timeout", namespace)
		}

		log.Debug("Waiting for PVCs to be removed", "namespace", namespace, "remaining", len(resp.Items))
		time.Sleep(poll)
	}
}
