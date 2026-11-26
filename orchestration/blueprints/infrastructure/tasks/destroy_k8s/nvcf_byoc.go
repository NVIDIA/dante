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
	NVCFBYOCIACModule = "k8s_deployment/aws/ovonsm/envs/byoc"
)

func (t Task) destroyNVCFBYOC(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Info(fmt.Sprintf("Destroying EKS cluster %s...", t.conf.ClusterName))
	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed to init tofu for destroy EKS: %w", err)
	}
	aws := aws.NewClient(t.clients.AWS)
	_ = aws

	err = tc.Init(tofu.InitRequest{
		Module: NVCFBYOCIACModule,
	})
	if err != nil {
		log.Notice("Failed: Init tofu for EKS")
		return r, fmt.Errorf("failed to init tofu for EKS: %w", err)
	}

	args := map[string]any{
		"cluster_name":                    t.conf.ClusterName,
		"s3_bucket_name":                  fmt.Sprintf("%s-avsim-results", t.conf.ClusterName),
		"region":                          t.clients.AWS.Region,
		"enable_cloudwatch_observability": true,
	}

	// Add availability zones if specified
	if len(t.conf.EKS.AvailabilityZones) > 0 {
		args["availability_zones"] = t.conf.EKS.AvailabilityZones
	}

	// Add node AMI ID if specified
	if t.conf.EKS.NodeAMIId != "" {
		args["node_ami_id"] = t.conf.EKS.NodeAMIId
	}

	// Add instance type overrides if specified
	if t.conf.EKS.ComputeInstanceType != "" {
		args["compute_instance_type_override"] = t.conf.EKS.ComputeInstanceType
	}
	if t.conf.EKS.GPUInstanceType != "" {
		args["gpu_instance_type_override"] = t.conf.EKS.GPUInstanceType
	}

	log.Notice("OK: Init tofu for EKS")

	// Run escape hatch if enabled
	err = t.nukeKubernetesResources(tc, NVCFBYOCIACModule)
	if err != nil {
		log.Warn("Failed to nuke kubernetes resources (continuing anyway)", "error", err)
	}

	req := tofu.DestroyRequest{
		Module:      NVCFBYOCIACModule,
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
