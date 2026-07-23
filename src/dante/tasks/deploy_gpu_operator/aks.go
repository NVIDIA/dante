// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

// runAKS handles GPU operator deployment for AKS environments
// When MIG is enabled, enables the MIG manager component
func (t *Task) runAKS(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf

	// Check if MIG is enabled from deploy-k8s results
	if r.DeployK8s != nil && r.DeployK8s.AKS.MIGEnabledValue() {
		log.Notice("MIG mode detected - disabling GPU operator MIG manager",
			"mig_profile", r.DeployK8s.AKS.MIGGPUInstanceProfile,
			"mig_vm_size", r.DeployK8s.AKS.MIGVMSize,
			"reason", "AKS manages MIG at infrastructure level via gpu_instance parameter")

		// Initialize Values map if not already set
		if cfg.Values == nil {
			cfg.Values = make(map[string]any)
		}

		// DISABLE the GPU operator's MIG manager for AKS
		// AKS manages MIG configuration at the node pool level via the gpu_instance parameter
		// The GPU operator's MIG manager would override AKS's configuration if enabled
		// With MIG manager disabled, the device plugin will detect the pre-configured MIG devices
		cfg.Values["migManager"] = map[string]any{
			"enabled": false,
		}

		// Configure driver version for MIG support
		// MIG requires driver version 580+ for H100 support
		// The GPU operator will compile and install the driver on AKS nodes
		// Note: usePrecompiled is NOT used because NVIDIA doesn't publish pre-compiled
		// drivers for every Azure kernel version - let the operator build from source

		// Use driver version from config, fallback to default if not specified
		driverVersion := r.DeployK8s.AKS.MIGDriverVersion
		if driverVersion == "" {
			driverVersion = "580.126.09" // Default: Latest 580 driver with H100 MIG support
		}

		cfg.Values["driver"] = map[string]any{
			"enabled": true,
			"version": driverVersion,
			"upgradePolicy": map[string]any{
				"autoUpgrade":         true, // Enable automatic upgrade of pre-installed drivers
				"maxParallelUpgrades": 1,    // Upgrade one node at a time
				"maxUnavailable":      "25%",
				"waitForCompletion":   map[string]any{"timeoutSeconds": 0},
				"gpuPodDeletion":      map[string]any{"force": false, "timeoutSeconds": 300},
				"drain":               map[string]any{"enable": false},
			},
		}

		// For AKS, the device plugin doesn't need custom config since MIG is pre-configured
		// The GPU operator's default device plugin behavior works with AKS's MIG setup
		// "single" strategy (default): exposes MIG devices as nvidia.com/gpu resources
		migStrategy := r.DeployK8s.AKS.MIGStrategy
		if migStrategy == "" {
			migStrategy = "single" // default to single if not specified
		}

		log.Notice("GPU operator configured for AKS MIG",
			"mig_manager", "disabled",
			"mig_profile", r.DeployK8s.AKS.MIGGPUInstanceProfile,
			"mig_strategy", migStrategy,
			"driver_version", driverVersion,
			"note", "MIG pre-configured by AKS at node pool level - GPU operator device plugin will detect it")
	} else {
		log.Notice("MIG not enabled - deploying GPU operator without MIG configuration")
	}

	// Update task config with modified values
	t.conf = cfg

	// Delegate to generic Kubernetes implementation for actual deployment
	return t.runGenericK8s(r)
}
