// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package quota_check

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/azure"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
)

func validateMIGConfig(mig types.MIGConfig) error {
	validVMTypes := map[string]bool{
		"Standard_NC40ads_H100_v5": true,
		"Standard_ND96isr_H100_v5": true,
		"Standard_NC96ads_A100_v4": true,
		"Standard_ND96asr_A100_v4": true,
	}
	if !validVMTypes[mig.VMType] {
		return fmt.Errorf("invalid VM type for MIG: %s", mig.VMType)
	}

	validProfiles := map[string]bool{
		"MIG1g": true, "MIG2g": true, "MIG3g": true,
		"MIG4g": true, "MIG7g": true,
	}
	if !validProfiles[mig.GPUInstanceProfile] {
		return fmt.Errorf("invalid GPU instance profile: %s", mig.GPUInstanceProfile)
	}

	if mig.Strategy != "single" && mig.Strategy != "mixed" {
		return fmt.Errorf("invalid MIG strategy: %s", mig.Strategy)
	}

	if mig.NodeCount < mig.MinCount || mig.NodeCount > mig.MaxCount {
		return fmt.Errorf("node_count must be between min_count and max_count")
	}

	return nil
}

func (t Task) checkAKSQuotas(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	ctx := context.Background()

	// Initialize Azure client with subscription ID from config
	azClient := azure.NewClient(t.w.AKS)
	location := t.w.AKS.Location
	resourceGroup := t.w.AKS.ResourceGroup

	log.Info(fmt.Sprintf("Checking if resource group already exists: %s", resourceGroup))

	// Check if resource group already exists - it must be unique within the subscription
	exists, err := azClient.ResourceGroupExists(ctx, resourceGroup)
	if err != nil {
		log.Notice(fmt.Sprintf("Failed: Error checking resource group existence: %v", err))
		return r, fmt.Errorf("failed to check resource group existence: %w", err)
	}
	if exists {
		log.Notice(fmt.Sprintf("Failed: Resource group '%s' already exists. Resource group name must be unique within the subscription", resourceGroup))
		return r, fmt.Errorf("resource group '%s' already exists. Resource group name must be unique within the subscription", resourceGroup)
	}

	log.Info("Checking resource provider registration to make sure AKS is available")

	// Check if resource group exists and ensure provider is registered
	err = azClient.EnsureResourceProviders(ctx)
	if err != nil {
		log.Notice(fmt.Sprintf("Failed: Resource provider registration: %v", err))
		return r, fmt.Errorf("resource group check failed: %w", err)
	}

	log.Info(fmt.Sprintf("Checking quotas for location: %s", location))

	// Check VM types to validate
	vmTypesToCheck := azure.DefaultVMTypes()

	// Validate and add MIG VM type if enabled
	if t.w.Tasks.DeployK8s.AKS.MIG.Enabled {
		if err := validateMIGConfig(t.w.Tasks.DeployK8s.AKS.MIG); err != nil {
			return r, fmt.Errorf("invalid MIG configuration: %w", err)
		}
		vmTypesToCheck = append(vmTypesToCheck, t.w.Tasks.DeployK8s.AKS.MIG.VMType)
		log.Info(fmt.Sprintf("MIG enabled, checking quota for: %s", t.w.Tasks.DeployK8s.AKS.MIG.VMType))
	}

	// Get VM type core counts for the default VM types (including Standard_NV36ads_A10_v5)
	resp, err := azClient.GetVMTypeCoreCount(ctx, azure.GetVMTypeCoreCountRequest{
		ExcludeDefaultVMTypes: false,
		DisableCacheUsage:     true, // Force check actual availability
		Location:              location,
		VMTypes:               vmTypesToCheck,
	})
	if err != nil {
		return r, fmt.Errorf("failed to get VM type core counts: %w", err)
	}

	// Check each VM type for availability
	for _, vmType := range vmTypesToCheck {
		availableCores, exists := resp.VMTypeCoreCounts[vmType]
		if !exists {
			log.Notice(fmt.Sprintf("Failed: VM type %s is not available in location %s", vmType, location))
			return r, fmt.Errorf("VM type %s is not available in location %s", vmType, location)
		}

		// Get the required cores for this VM type
		requiredCores := azure.GetRequiredCores(vmType)
		if availableCores < requiredCores {
			log.Notice(fmt.Sprintf("Failed: Insufficient vCPU quota for %s in %s. Available: %d, Required: %d",
				vmType, location, availableCores, requiredCores))
			return r, fmt.Errorf("insufficient vCPU quota for %s in %s (available: %d, required: %d)",
				vmType, location, availableCores, requiredCores)
		}

		log.Info(fmt.Sprintf("VM Type: %s, Available vCPUs: %d, Required vCPUs: %d",
			vmType, availableCores, requiredCores))
	}

	// Also check the VM family quotas
	familyResp, err := azClient.CountAZVCPUs(ctx, azure.CountAZVCPUsRequest{
		ExcludeDefaultFamilies: false,
		Location:               location,
	})
	if err != nil {
		return r, fmt.Errorf("failed to get VM family core counts: %w", err)
	}

	// Check if all required VM families are available with sufficient quota
	for _, family := range azure.DefaultVMFamilies() {
		availableCores, exists := familyResp.FamilyCounts[family]
		if !exists {
			log.Notice(fmt.Sprintf("Failed: VM family %s is not available in location %s", family, location))
			return r, fmt.Errorf("VM family %s is not available in location %s", family, location)
		}

		log.Info(fmt.Sprintf("VM Family: %s, Available vCPUs: %d", family, availableCores))
	}

	log.Notice("OK: All required VM types and families are available with sufficient quota")
	return r, nil
}
