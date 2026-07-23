// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_k8s

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
)

const (
	EKSIACModule = "k8s_deployment/aws"
)

func (t Task) effectiveEKSOmniverseStack() string {
	if t.conf.EKS.OmniverseStack != "" {
		return t.conf.EKS.OmniverseStack
	}
	return t.workflowConf.Tasks.DeployK8s.EKS.OmniverseStack
}

func (t Task) getEKSModulePath() string {
	switch t.effectiveEKSOmniverseStack() {
	case "", "ovonsm":
		return EKSIACModule + "/ovonsm/envs/byoc"
	default:
		return EKSIACModule + "/" + t.effectiveEKSOmniverseStack()
	}
}

func (t Task) destroyEKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// Prefer an explicit destroy cluster_name, but fall back to the deploy-k8s cluster_name
	clusterName := t.conf.ClusterName
	if clusterName == "" {
		clusterName = t.workflowConf.Tasks.DeployK8s.ClusterName
	}
	log.Info(fmt.Sprintf("Destroying EKS cluster %s...", clusterName))
	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed to init tofu for destroy EKS: %w", err)
	}
	awsClient := aws.NewClient(t.clients.AWS)
	_ = awsClient

	err = tc.Init(tofu.InitRequest{
		Module: t.getEKSModulePath(),
	})
	if err != nil {
		log.Notice("Failed: Init tofu for EKS")
		return r, fmt.Errorf("failed to init tofu for EKS: %w", err)
	}

	log.Notice("OK: Init tofu for EKS")

	// Run escape hatch if enabled
	err = t.nukeKubernetesResources(tc, t.getEKSModulePath())
	if err != nil {
		log.Warn("Failed to nuke kubernetes resources (continuing anyway)", "error", err)
	}

	args := map[string]any{
		"cluster_name": clusterName,
		"region":       t.clients.AWS.Region,
	}
	availabilityZones := t.conf.EKS.AvailabilityZones
	if len(availabilityZones) == 0 {
		availabilityZones = t.workflowConf.Tasks.DeployK8s.EKS.AvailabilityZones
	}
	if len(availabilityZones) > 0 {
		args["availability_zones"] = availabilityZones
	}

	req := tofu.DestroyRequest{
		Module:      t.getEKSModulePath(),
		Args:        args,
		SkipRefresh: *t.conf.EscapeHatchClearKubeFromState, // Skip refresh when we've cleared kube resources
	}
	err = tc.Destroy(req)
	if err != nil {
		log.Notice("Failed: Destroy tofu for EKS")
		return r, fmt.Errorf("failed to destroy tofu for EKS: %w", err)
	}
	log.Notice("OK: Destroy tofu for EKS")
	return r, nil
}
