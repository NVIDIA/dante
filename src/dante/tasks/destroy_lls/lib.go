// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_lls

import (
	"context"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_lls/types"
)

// TODO: @amata: add kferris's cleanup script to destroy the LLS

const (
	TaskName    = "destroy-lls"
	Description = "Destroys LLS VM deployment and AWS resources"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing destroy-lls")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DestroyLls,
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
		log.Notice("skipping vm-operator destroy step")
		return r, nil
	}

	// Check if cluster exists - if GetKubeConfig was run and cluster doesn't exist, return early
	if r.GetKubeConfig != nil && !r.GetKubeConfig.ClusterExists {
		log.Notice("Cluster does not exist, skipping destroy-lls")
		return r, nil
	}

	h := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// Hardcoded VMDeployment name since helm chart always creates "rp-vm-deployment"
	vmDeploymentName := "rp-vm-deployment"
	helmReleaseName := cfg.Name

	if err := k.DeleteResource(kubectl.DeleteResourceRequest{
		Name:         vmDeploymentName,
		Namespace:    cfg.Namespace,
		ResourceName: "vmdeployments",
	}); err != nil {
		log.Warn("Failed to delete VMDeployment", "error", err)
	}

	if err := waitForResourceDeletion(k, vmDeploymentName, cfg.Namespace, "vmdeployments", 120, 5); err != nil {
		log.Warn("Failed to wait for VMDeployment deletion", "error", err)
	}

	log.Notice("VMDeployment successfully deleted, AWS resources cleaned up")

	// Note: Ideally, the VM Operator sidecar should handle this step.
	// However, as a temporary measure, we're performing the cleanup here.
	clusterName := cfg.ClusterName
	if clusterName != "" {
		log.Notice("Cleaning up security groups for cluster", "cluster", clusterName)

		// Clean up security groups by the lls:cluster-name tag
		awsClient := aws.NewClient(t.clients.AWS)
		if err := awsClient.CleanupSecurityGroupsByTag(context.Background(), "lls:cluster-name", clusterName); err != nil {
			log.Warn("Failed to cleanup security groups", "error", err)
		}
	} else {
		log.Warn("cluster_name not set, skipping security group cleanup")
	}

	if err := h.Uninstall(helm.UninstallRequest{
		Name:      helmReleaseName,
		Namespace: cfg.Namespace,
	}); err != nil {
		log.Warn("Failed to uninstall helm release", "error", err)
	}

	// Best-effort cleanup of PVCs to help namespace terminate quicker
	_ = k.DeletePVCsInNamespace(kubectl.DeletePVCsInNamespaceRequest{Namespace: cfg.Namespace})

	if err := k.DeleteNamespace(kubectl.DeleteNamespaceRequest{
		Namespace: cfg.Namespace,
	}); err != nil {
		log.Warn("Failed to delete namespace", "error", err)
	}

	return r, nil
}

func waitForResourceDeletion(k kubectl.Client, name, namespace, resourceName string, timeoutSeconds int, pollIntervalSeconds int) error {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	poll := time.Duration(pollIntervalSeconds) * time.Second
	for {
		resp, err := k.GetResources(kubectl.GetResourcesRequest{
			Name:      resourceName,
			Namespace: namespace,
		})
		if err != nil {
			log.Warn("Failed to get resources", "error", err)
			return err
		}
		if len(resp.Items) == 0 {
			log.Notice("Resource deleted", "name", name, "namespace", namespace, "resourceName", resourceName)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("resource %s/%s not deleted within timeout", namespace, resourceName)
		}
		log.Debug("Waiting for resource deletion", "name", name, "namespace", namespace, "resourceName", resourceName, "remaining", len(resp.Items))
		time.Sleep(poll)
	}
}
