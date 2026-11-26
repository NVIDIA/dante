// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_system

import (
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

// countGpuNodesByNodeTypeLabel counts nodes labeled with node-type=gpu and logs the count.
func (t Task) countGpuNodesByNodeTypeLabel(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Info("Checking gpu node count via node-type label")
	kube, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	const (
		maxAttempts  = 10
		pollInterval = 5 * time.Second
	)

	var gpuNodeCount int
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		nodes, err := kube.GetNodes()
		if err != nil {
			return r, fmt.Errorf("failed to get nodes: %w", err)
		}
		gpuNodeCount = 0
		for _, n := range nodes.Items {
			labels := n.Metadata.Labels
			if v, ok := labels["node-type"]; ok && v == "gpu" {
				gpuNodeCount += 1
			}
		}
		if gpuNodeCount > 0 {
			break
		}
		if attempt < maxAttempts {
			log.Warn("No GPU nodes present in cluster (by node-type label), retrying", "attempt", attempt, "remaining", maxAttempts-attempt)
			time.Sleep(pollInterval)
		}
	}

	if gpuNodeCount == 0 {
		log.Warn("No GPU nodes present in cluster (by node-type label) after retries")
	} else {
		log.Info("GPU Nodes present (by node-type label)", "nodes", gpuNodeCount)
	}
	return r, nil
}

// waitForCudaDriverVersionLabel polls until any node has the CUDA driver version label,
// then logs the value and returns. Times out after 5 minutes.
func (t Task) waitForCudaDriverVersionLabel(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	const (
		labelKey     = "nvidia.com/cuda.driver-version.full"
		pollInterval = 5 * time.Second
		timeout      = 15 * time.Minute
	)

	log.Info("Waiting for CUDA driver version label to be present on any node", "label", labelKey)
	kube, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		nodes, err := kube.GetNodes()
		if err != nil {
			return r, fmt.Errorf("failed to get nodes: %w", err)
		}
		for _, n := range nodes.Items {
			if val, ok := n.Metadata.Labels[labelKey]; ok && val != "" {
				log.Info("Found CUDA driver version label", "node", n.Metadata.Name, "label", labelKey, "value", val)
				return r, nil
			}
		}
		time.Sleep(pollInterval)
	}
	return r, fmt.Errorf("timeout waiting for label %q on any node", labelKey)
}

// checkNodeLabelsByNodeTypeLabel first counts GPU nodes via the node-type label,
// then waits for the CUDA driver version label and logs its value.
func (t Task) checkNodeLabelsByNodeTypeLabel(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	var err error
	// Log instance types for all nodes in the cluster
	r, err = t.logClusterNodeInstanceTypes(r)
	if err != nil {
		return r, err
	}
	r, err = t.countGpuNodesByNodeTypeLabel(r)
	if err != nil {
		return r, err
	}
	return t.waitForCudaDriverVersionLabel(r)
}

// logClusterNodeInstanceTypes queries nodes and logs their instance types.
// Uses standard Kubernetes labels: node.kubernetes.io/instance-type (preferred)
// and beta.kubernetes.io/instance-type (legacy), falling back to "unknown".
func (t Task) logClusterNodeInstanceTypes(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	kube, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}
	nodes, err := kube.GetNodes()
	if err != nil {
		return r, fmt.Errorf("failed to get nodes: %w", err)
	}

	instanceTypeCounts := map[string]int{}
	for _, n := range nodes.Items {
		labels := n.Metadata.Labels
		itype := labels["node.kubernetes.io/instance-type"]
		if itype == "" {
			itype = labels["beta.kubernetes.io/instance-type"]
		}
		if itype == "" {
			itype = "unknown"
		}
		instanceTypeCounts[itype] += 1
		log.Info("Node instance type", "node", n.Metadata.Name, "instance_type", itype)
	}
	log.Info("Cluster instance types summary", "instance_types", instanceTypeCounts)
	return r, nil
}
