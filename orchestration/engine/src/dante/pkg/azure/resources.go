// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package azure

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resources/armresources"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// ResourceGroupExists checks if a resource group exists in the subscription
func (c client) ResourceGroupExists(ctx context.Context, resourceGroupName string) (bool, error) {
	cred, err := c.newCredential()
	if err != nil {
		log.Error(fmt.Sprintf("failed to get credentials: %v", err))
		return false, fmt.Errorf("failed to get credentials: %w", err)
	}

	// Create resource groups client
	client, err := armresources.NewResourceGroupsClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		log.Error(fmt.Sprintf("failed to create resource groups client: %v", err))
		return false, fmt.Errorf("failed to create resource groups client: %w", err)
	}

	// Check if resource group exists
	_, err = client.Get(ctx, resourceGroupName, nil)
	if err != nil {
		// If we get a 404 error, the resource group doesn't exist
		// Other errors indicate actual problems
		if isResourceNotFoundError(err) {
			return false, nil
		}
		return false, fmt.Errorf("failed to check resource group existence: %w", err)
	}

	return true, nil
}

// isResourceNotFoundError checks if the error indicates that the resource was not found
func isResourceNotFoundError(err error) bool {
	// Check if the error message contains "not found" or similar patterns
	var respErr *azcore.ResponseError
	if errors.As(err, &respErr) {
		return respErr.StatusCode == http.StatusNotFound
	}
	return false
}

// DeleteResourceGroup deletes an Azure resource group and waits for completion.
// If the resource group does not exist, the call is a no-op.
func (c client) DeleteResourceGroup(ctx context.Context, resourceGroupName string) error {
	cred, err := c.newCredential()
	if err != nil {
		log.Error(fmt.Sprintf("failed to get credentials: %v", err))
		return fmt.Errorf("failed to get credentials: %w", err)
	}

	client, err := armresources.NewResourceGroupsClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		log.Error(fmt.Sprintf("failed to create resource groups client: %v", err))
		return fmt.Errorf("failed to create resource groups client: %w", err)
	}

	// Start deletion. If RG is already gone, treat as success.
	poller, err := client.BeginDelete(ctx, resourceGroupName, nil)
	if err != nil {
		if isResourceNotFoundError(err) {
			log.Notice(fmt.Sprintf("Resource group %s already deleted", resourceGroupName))
			return nil
		}
		return fmt.Errorf("failed to start resource group deletion: %w", err)
	}

	// Wait for deletion to complete
	_, err = poller.PollUntilDone(ctx, nil)
	if err != nil {
		// If the final result indicates not found, consider it deleted
		if isResourceNotFoundError(err) {
			log.Notice(fmt.Sprintf("Resource group %s deleted", resourceGroupName))
			return nil
		}
		return fmt.Errorf("failed to complete resource group deletion: %w", err)
	}

	log.Notice("Deleted Resource Group", "name", resourceGroupName)
	return nil
}

func (c client) EnsureResourceProviders(ctx context.Context) error {
	cred, err := c.newCredential()
	if err != nil {
		log.Error(fmt.Sprintf("failed to get credentials: %v", err))
		return fmt.Errorf("failed to get credentials: %w", err)
	}

	// Create providers client to check registration
	providersClient, err := armresources.NewProvidersClient(c.conf.SubscriptionID, cred, nil)
	if err != nil {
		log.Error(fmt.Sprintf("failed to create providers client: %v", err))
		return fmt.Errorf("failed to create providers client: %w", err)
	}

	// List of required providers for AKS with Log Analytics
	requiredProviders := []string{
		"Microsoft.ContainerService",
		"Microsoft.OperationalInsights",
	}

	// Check if all required providers are registered
	pager := providersClient.NewListPager(nil)
	providerStates := make(map[string]string)

	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			log.Error(fmt.Sprintf("Failed to get providers: %v", err))
			continue
		}

		for _, provider := range page.Value {
			if provider.Namespace != nil && provider.RegistrationState != nil {
				for _, required := range requiredProviders {
					if *provider.Namespace == required {
						providerStates[required] = *provider.RegistrationState
						break
					}
				}
			}
		}
	}

	// Register any providers that are not registered
	for _, providerName := range requiredProviders {
		state, exists := providerStates[providerName]
		if !exists {
			log.Notice(fmt.Sprintf("Provider %s not found in subscription", providerName))
			continue
		}

		if state == "Registered" {
			log.Notice(fmt.Sprintf("%s provider is already registered", providerName))
		} else {
			log.Notice(fmt.Sprintf("%s provider is not registered (state: %s). Registering now...", providerName, state))

			// Register the provider
			resp, err := providersClient.Register(ctx, providerName, nil)
			if err != nil {
				log.Error(fmt.Sprintf("Failed to register provider %s: %v", providerName, err))
				return nil
			}

			if resp.RegistrationState != nil && *resp.RegistrationState == "Registered" {
				log.Notice(fmt.Sprintf("Successfully registered %s provider", providerName))
			} else {
				registrationState := "unknown"
				if resp.RegistrationState != nil {
					registrationState = *resp.RegistrationState
				}
				log.Error(fmt.Sprintf("Provider %s registration ended with state: %s", providerName, registrationState))
				return fmt.Errorf("failed to register provider %s: %w", providerName, err)
			}
		}
	}

	return nil
}
