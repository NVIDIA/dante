// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package azure

import (
	"context"
	"fmt"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

var (
	defaultVMFamilies = []string{
		"Standard_NV",
	}
)

// DefaultVMFamilies returns the list of default VM families that should be available
func DefaultVMFamilies() []string {
	return defaultVMFamilies
}

type CountAZVCPUsRequest struct {
	ExcludeDefaultFamilies bool
	Families               []string
	Location               string
}

type CountAZVCPUsResponse struct {
	FamilyCounts map[string]int32
}

func (c client) CountAZVCPUs(ctx context.Context, req CountAZVCPUsRequest) (resp CountAZVCPUsResponse, err error) {
	cred, err := c.newCredential()
	if err != nil {
		return resp, fmt.Errorf("failed to get credentials: %w", err)
	}

	client, err := armcompute.NewVirtualMachinesClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		return resp, fmt.Errorf("failed to create compute client: %w", err)
	}

	families := req.Families
	if !req.ExcludeDefaultFamilies {
		families = append(families, defaultVMFamilies...)
	}

	resp.FamilyCounts = make(map[string]int32)
	pager := client.NewListAllPager(nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return resp, fmt.Errorf("failed to list virtual machines: %w", err)
		}

		for _, vm := range page.Value {
			if vm.Properties == nil || vm.Properties.HardwareProfile == nil {
				continue
			}

			vmSize := string(*vm.Properties.HardwareProfile.VMSize)
			for _, family := range families {
				if strings.HasPrefix(vmSize, family) {
					// Get the VM size info to count vCPUs
					sizeClient, err := armcompute.NewVirtualMachineSizesClient(c.conf.SubscriptionID, cred, nil)
					if err != nil {
						continue
					}

					sizePager := sizeClient.NewListPager(req.Location, nil)
					for sizePager.More() {
						sizePage, err := sizePager.NextPage(ctx)
						if err != nil {
							continue
						}

						for _, size := range sizePage.Value {
							if string(*size.Name) == vmSize {
								resp.FamilyCounts[family] += *size.NumberOfCores
								break
							}
						}
					}
					break
				}
			}
		}
	}
	return resp, nil
}

var (
	defaultVMTypes = []string{
		"Standard_NV36ads_A10_v5",
	}

	// For devs
	// Add instance counts we know ahead of time to this list
	hardCodedVMCounts = map[string]int32{
		"Standard_NV36ads_A10_v5":  36,
		"Standard_NC40ads_H100_v5": 40,
		"Standard_ND96isr_H100_v5": 96,
		"Standard_NC96ads_A100_v4": 96,
		"Standard_ND96asr_A100_v4": 96,
	}
)

// DefaultVMTypes returns the list of default VM types that should be available
func DefaultVMTypes() []string {
	return defaultVMTypes
}

type GetVMTypeCoreCountRequest struct {
	ExcludeDefaultVMTypes bool
	DisableCacheUsage     bool
	VMTypes               []string
	Location              string
}

type GetVMTypeCoreCountResponse struct {
	VMTypeCoreCounts map[string]int32
}

// GetRequiredCores returns the number of vCPUs required for a given VM type
func GetRequiredCores(vmType string) int32 {
	if cores, ok := hardCodedVMCounts[vmType]; ok {
		return cores
	}
	return 0
}

func (c client) GetVMTypeCoreCount(ctx context.Context, req GetVMTypeCoreCountRequest) (resp GetVMTypeCoreCountResponse, err error) {
	cred, err := c.newCredential()
	if err != nil {
		return resp, fmt.Errorf("failed to get credentials: %w", err)
	}

	resp.VMTypeCoreCounts = make(map[string]int32)

	vmTypes := req.VMTypes
	if !req.ExcludeDefaultVMTypes {
		vmTypes = append(vmTypes, defaultVMTypes...)
	}

	// First check actual quota availability
	usageClient, err := armcompute.NewUsageClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		return resp, fmt.Errorf("failed to create usage client: %w", err)
	}

	fmt.Printf("\nChecking quotas for subscription %s in location %s:\n", c.conf.SubscriptionID, req.Location)
	log.Notice(fmt.Sprintf("Checking quotas for subscription %s in location %s", c.conf.SubscriptionID, req.Location))
	fmt.Printf("----------------------------------------\n")

	// Map to store VM type to possible quota name patterns
	vmTypeToQuotaPatterns := make(map[string][]string)
	// Map VM types to their quota names - looking for available vCPUs
	for _, vmType := range vmTypes {
		switch vmType {
		case "Standard_NV36ads_A10_v5":
			vmTypeToQuotaPatterns[vmType] = []string{
				"standardNVadsA10v5Family",
			}
		case "Standard_NC40ads_H100_v5":
			vmTypeToQuotaPatterns[vmType] = []string{
				"standardNCadsH100v5Family",
				"standardNCADSH100v5Family",
				"NCadsH100v5",
			}
		case "Standard_ND96isr_H100_v5":
			vmTypeToQuotaPatterns[vmType] = []string{
				"standardNDsrH100v5Family",
			}
		case "Standard_NC96ads_A100_v4":
			vmTypeToQuotaPatterns[vmType] = []string{
				"standardNCadsA100v4Family",
			}
		case "Standard_ND96asr_A100_v4":
			vmTypeToQuotaPatterns[vmType] = []string{
				"standardNDasrA100v4Family",
			}
		default:
			// For other VM types, use the default family mapping
			parts := strings.Split(vmType, "_")
			if len(parts) > 1 {
				family := strings.Join(parts[:2], " ")
				vmTypeToQuotaPatterns[vmType] = []string{
					fmt.Sprintf("%s Family", family),
				}
			}
		}
	}

	// Initialize all VM types to 0 cores (unavailable)
	for _, vmType := range vmTypes {
		resp.VMTypeCoreCounts[vmType] = 0
	}

	// Check quota availability first
	usagePager := usageClient.NewListPager(req.Location, nil)
	quotaFound := make(map[string]bool)

	// Collect all quota names first for debugging
	allQuotaNames := []string{}

	for usagePager.More() {
		page, err := usagePager.NextPage(ctx)
		if err != nil {
			return resp, fmt.Errorf("failed to list usage: %w", err)
		}

		for _, usage := range page.Value {
			if usage.Name == nil || usage.Name.Value == nil || usage.Limit == nil || usage.CurrentValue == nil {
				continue
			}

			usageName := *usage.Name.Value
			allQuotaNames = append(allQuotaNames, usageName)

			// Log A10v5 and H100 related quotas for debugging
			if strings.Contains(strings.ToLower(usageName), "nvadsa10v5") ||
				strings.Contains(strings.ToLower(usageName), "h100") ||
				strings.Contains(strings.ToLower(usageName), "ncads") {
				limit := int64(*usage.Limit)
				current := int64(*usage.CurrentValue)
				available := limit - current
				fmt.Printf("Found quota: %s\n  - Limit: %d\n  - Current Usage: %d\n  - Available: %d\n\n",
					usageName, limit, current, available)
			}

			for vmType, patterns := range vmTypeToQuotaPatterns {
				for _, pattern := range patterns {
					// Look for the quota name that contains our pattern but isn't specifically about dedicated cores
					if strings.Contains(strings.ToLower(usageName), strings.ToLower(pattern)) &&
						!strings.Contains(strings.ToLower(usageName), "dedicated") {
						quotaFound[vmType] = true
						// Calculate available quota (limit - current usage)
						limit := int64(*usage.Limit)
						current := int64(*usage.CurrentValue)
						available := int32(limit - current)
						if available <= 0 {
							// No quota available
							resp.VMTypeCoreCounts[vmType] = 0
						} else {
							// Store the available quota
							resp.VMTypeCoreCounts[vmType] = available
						}
						fmt.Printf("✓ Matched quota for %s:\n  Pattern: %s\n  Available: %d vCPUs\n\n",
							vmType, pattern, available)
						log.Notice(fmt.Sprintf("Matched quota for %s: %s, available: %d vCPUs", vmType, pattern, available))
						break
					}
				}
			}
		}
	}

	fmt.Printf("----------------------------------------\n")

	// Log if we didn't find quota for any VM types
	for vmType, patterns := range vmTypeToQuotaPatterns {
		if !quotaFound[vmType] {
			fmt.Printf("❌ No matching quota found for %s\n", vmType)
			log.Error(fmt.Sprintf("No matching quota found for %s", vmType))
			fmt.Printf("  Tried patterns:\n")
			for _, pattern := range patterns {
				fmt.Printf("  - %s\n", pattern)
			}
			fmt.Printf("\n  All available quota names in %s:\n", req.Location)
			for _, qName := range allQuotaNames {
				fmt.Printf("    - %s\n", qName)
			}
			fmt.Printf("\n")
		}
	}

	// Now check if the VM types actually exist in the location
	sizeClient, err := armcompute.NewVirtualMachineSizesClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		return resp, fmt.Errorf("failed to create VM sizes client: %w", err)
	}

	// Track which VM types we've found
	foundVMs := make(map[string]bool)

	sizePager := sizeClient.NewListPager(req.Location, nil)
	for sizePager.More() {
		page, err := sizePager.NextPage(ctx)
		if err != nil {
			return resp, fmt.Errorf("failed to list VM sizes: %w", err)
		}

		for _, size := range page.Value {
			sizeName := string(*size.Name)
			for _, vmType := range vmTypes {
				if sizeName == vmType {
					foundVMs[vmType] = true
					fmt.Printf("Found VM size %s in location %s\n", vmType, req.Location)
					// If we have quota but the VM doesn't exist in the location,
					// or if the VM exists but we have no quota, return 0
					if resp.VMTypeCoreCounts[vmType] == 0 {
						continue
					}
					// We have both quota and the VM exists, use the minimum of
					// available quota and required cores
					requiredCores := GetRequiredCores(vmType)
					if resp.VMTypeCoreCounts[vmType] > requiredCores {
						resp.VMTypeCoreCounts[vmType] = requiredCores
					}
				}
			}
		}
	}

	// Set core count to 0 for any VM types that don't exist in the location
	for _, vmType := range vmTypes {
		if !foundVMs[vmType] {
			fmt.Printf("Warning: VM type %s not found in location %s\n", vmType, req.Location)
			log.Error(fmt.Sprintf("VM type %s not found in location %s", vmType, req.Location))
			resp.VMTypeCoreCounts[vmType] = 0
		}
	}

	return resp, nil
}
