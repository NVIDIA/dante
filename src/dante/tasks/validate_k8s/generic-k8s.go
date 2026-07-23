// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_k8s

import (
	"fmt"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_k8s/types"
)

// NOTES ON GenericK8s VALIDATION
// Here are the current list of pre-reqs we are validating for the a generic-k8s installation:
// 1. VALIDATE SYSTEM NODE GROUP EXISTS: ∃ node with in node group system
// 2. VALIDATE GPU NODE GROUP EXISTS: ∃ node with in node group gpu
// 3. VALIDATE GPU NODE GROUP GPU PRESENT: ∀ node with in node group gpu, nvidia.com/gpu.present=true
// 4. VALIDATE GPU NODE GROUP HAS ENOUGH GPUS: ∀ node with in node group gpu, nvidia.com/gpu.count >= config.ValidateNvidiaGPUs.MinimumGPUsPerNode
// 5. VALIDATE GPU NODE GROUP HAS ENOUGH CPUs: ∀ node with in node group gpu, CPUs >= config.ValidateCPUs.MinimumCPUsPerNode
// 6. VALIDATE GPU NODE GROUP HAS ENOUGH MEMORY: ∀ node with in node group gpu, memory >= config.ValidateMemory.MinimumMemoryGigsPerNode

func (t Task) validateGenericK8s(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	out := types.Result{}

	// VALIDATE SYSTEM NODE GROUP EXISTS
	if !t.conf.ValidateSystemNodeGroup.Skip {
		clusterHasSystemNodeGroup, err := validateNodeGroup(t.kubeClient, t.conf.ValidateSystemNodeGroup.LabelSelector)
		if err != nil {
			return r, fmt.Errorf("failed to validate system node: %w", err)
		}
		if !clusterHasSystemNodeGroup {
			return r, fmt.Errorf("failed to find system node group")
		}
		log.Info("cluster has system node group", "clusterHasSystemNodeGroup", clusterHasSystemNodeGroup)
	} else {
		log.Info("skipping system node group validation")
	}

	// VALIDATE GPU NODE GROUP EXISTS
	if !t.conf.ValidateGPUNodeGroup.Skip {
		clusterHasGPUNodeGroup, err := validateNodeGroup(t.kubeClient, t.conf.ValidateGPUNodeGroup.LabelSelector)
		if err != nil {
			return r, fmt.Errorf("failed to validate gpu node group: %w", err)
		}
		if !clusterHasGPUNodeGroup {
			return r, fmt.Errorf("failed to find gpu node group")
		}
		log.Info("cluster has gpu node group", "clusterHasGPUNodeGroup", clusterHasGPUNodeGroup)
	} else {
		log.Info("skipping gpu node group validation")
	}

	// VALIDATE GPU NODE GROUP GPU PRESENT AND HAS ENOUGH GPUS
	if !t.conf.ValidateNvidiaGPUs.Skip {
		// VALIDATE GPU NODE GROUP GPU PRESENT
		clusterHasNvidiaGPUs, err := validateNvidiaGPUsPresent(t.kubeClient, t.conf.ValidateGPUNodeGroup.LabelSelector)
		if err != nil {
			return r, fmt.Errorf("failed to run validation for nvidia GPUs: %w", err)
		}
		if !clusterHasNvidiaGPUs {
			return r, fmt.Errorf("failed to find nvidia GPU node in node group %q", t.conf.ValidateGPUNodeGroup.LabelSelector)
		}
		log.Info("cluster has nvidia GPUs", "clusterHasNvidiaGPUs", clusterHasNvidiaGPUs)
		// VALIDATE GPU NODE GROUP HAS ENOUGH GPUS
		clusterHasEnoughNvidiaGPUs, err := validateNvidiaGPUsCountForAllNodes(t.kubeClient, t.conf.ValidateGPUNodeGroup.LabelSelector, t.conf.ValidateNvidiaGPUs.MinimumGPUsPerNode)
		if err != nil {
			return r, fmt.Errorf("failed to run validation for nvidia GPUs count: %w", err)
		}
		if !clusterHasEnoughNvidiaGPUs {
			return r, fmt.Errorf("failed to find enough nvidia GPUs in node group %q", t.conf.ValidateGPUNodeGroup.LabelSelector)
		}
		log.Info("cluster has enough nvidia GPUs", "clusterHasEnoughNvidiaGPUs", clusterHasEnoughNvidiaGPUs)
	} else {
		log.Info("skipping nvidia GPUs validation")
	}

	// VALIDATE GPU NODE GROUP HAS ENOUGH CPUs
	if !t.conf.ValidateCPUs.Skip {
		clusterHasEnoughCPUs, err := validateCPUs(t.kubeClient, t.conf.ValidateGPUNodeGroup.LabelSelector, t.conf.ValidateCPUs.MinimumCPUsPerNode)
		if err != nil {
			return r, fmt.Errorf("failed to validate CPUs: %w", err)
		}
		if !clusterHasEnoughCPUs.HasEnoughCPUs {
			return r, fmt.Errorf("cluster does not have enough CPUs")
		}
		log.Info("cluster has enough CPUs", "totalCPUs", clusterHasEnoughCPUs.TotalCPUs)
	} else {
		log.Info("skipping CPUs validation")
	}

	// VALIDATE GPU NODE GROUP HAS ENOUGH MEMORY
	if !t.conf.ValidateMemory.Skip {
		clusterHasEnoughMemory, err := validateMemory(t.kubeClient, t.conf.ValidateGPUNodeGroup.LabelSelector, t.conf.ValidateMemory.MinimumMemoryGigsPerNode)
		if err != nil {
			return r, fmt.Errorf("failed to validate memory: %w", err)
		}
		if !clusterHasEnoughMemory.HasEnoughMemory {
			return r, fmt.Errorf("cluster does not have enough memory")
		}
		log.Info("cluster has enough memory", "totalMemoryGigs", clusterHasEnoughMemory.TotalMemoryGigs)
	} else {
		log.Info("skipping memory validation")
	}

	r.ValidateK8s = &out
	return r, nil
}

// #########################################################
// VALIDATE SYSTEM AND GPU NODE GROUP
// #########################################################

func validateNodeGroup(kubeClient kubectl.Client, nodeLabel string) (bool, error) {
	nodes, err := kubeClient.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: nodeLabel,
	})
	if err != nil {
		return false, fmt.Errorf("could not get nodes from kube cluster: %w", err)
	}
	if len(nodes.Items) == 0 {
		return false, fmt.Errorf("no nodes found with label %q", nodeLabel)
	}
	return true, nil
}

// #########################################################
// VALIDATE GPU NODE GROUP
// #########################################################

func validateNvidiaGPUsPresent(kubeClient kubectl.Client, nodeLabel string) (bool, error) {
	nodes, err := kubeClient.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: fmt.Sprintf("nvidia.com/gpu.present=true,%s", nodeLabel),
	})
	if err != nil {
		return false, fmt.Errorf("could not get nodes from kube cluster: %w", err)
	}
	if len(nodes.Items) == 0 {
		return false, fmt.Errorf("no nodes found with label %q", "nvidia.com/gpu.present=true")
	}
	return len(nodes.Items) > 0, nil
}

func validateNvidiaGPUsCountForAllNodes(kubeClient kubectl.Client, nodeLabel string, minimumGPUs int) (bool, error) {
	nodes, err := kubeClient.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: fmt.Sprintf("nvidia.com/gpu.present=true,%s", nodeLabel),
	})
	if err != nil {
		return false, fmt.Errorf("could not get nodes from kube cluster: %w", err)
	}
	if len(nodes.Items) == 0 {
		return false, fmt.Errorf("no nodes found with label %q", "nvidia.com/gpu.present=true")
	}
	enoughGPUsPerNode := true
	for _, n := range nodes.Items {
		gpuCountStr, ok := n.Metadata.Labels["nvidia.com/gpu.count"]
		if !ok {
			return false, fmt.Errorf("nvidia.com/gpu.count label not found for node %q", n.Metadata.Name)
		}
		gpuCount, err := strconv.Atoi(gpuCountStr)
		if err != nil {
			return false, fmt.Errorf("failed to parse nvidia.com/gpu.count label for node %q: %w", n.Metadata.Name, err)
		}
		enoughGPUsPerNode = enoughGPUsPerNode && (gpuCount >= minimumGPUs)
	}
	return enoughGPUsPerNode, nil
}

// ValidateCPUsResult contains the result of CPU validation.
type ValidateCPUsResult struct {
	HasEnoughCPUs bool
	TotalCPUs     int
}

func validateCPUs(kubeClient kubectl.Client, nodeLabel string, minimumCPUs int) (ValidateCPUsResult, error) {
	nodes, err := kubeClient.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: nodeLabel,
	})
	if err != nil {
		return ValidateCPUsResult{}, fmt.Errorf("could not get nodes from kube cluster: %w", err)
	}
	totalCPUs := 0
	hasEnoughCPUs := true
	for _, n := range nodes.Items {
		cpuCount, err := n.Status.Capacity.ParseCPU()
		if err != nil {
			return ValidateCPUsResult{}, fmt.Errorf("failed to parse CPU capacity %q: %w", n.Status.Capacity.CPU, err)
		}
		totalCPUs += cpuCount
		hasEnoughCPUs = hasEnoughCPUs && (cpuCount >= minimumCPUs)
	}
	return ValidateCPUsResult{
		HasEnoughCPUs: hasEnoughCPUs,
		TotalCPUs:     totalCPUs,
	}, nil
}

// ValidateMemoryResult contains the result of memory validation.
type ValidateMemoryResult struct {
	HasEnoughMemory bool
	TotalMemoryGigs int
}

func validateMemory(kubeClient kubectl.Client, nodeLabel string, minimumMemoryGigs int) (ValidateMemoryResult, error) {
	nodes, err := kubeClient.GetNodesWithLabels(kubectl.GetNodesWithLabelsRequest{
		LabelSelector: nodeLabel,
	})
	if err != nil {
		return ValidateMemoryResult{}, fmt.Errorf("could not get nodes from kube cluster: %w", err)
	}
	totalMemory := 0
	hasEnoughMemory := true
	for _, n := range nodes.Items {
		memoryGiB, err := n.Status.Capacity.ParseMemoryGiB()
		if err != nil {
			return ValidateMemoryResult{}, fmt.Errorf("failed to parse memory capacity %q: %w", n.Status.Capacity.Memory, err)
		}
		totalMemory += memoryGiB
		hasEnoughMemory = hasEnoughMemory && (memoryGiB >= minimumMemoryGigs)
	}
	return ValidateMemoryResult{
		HasEnoughMemory: hasEnoughMemory,
		TotalMemoryGigs: totalMemory,
	}, nil
}
