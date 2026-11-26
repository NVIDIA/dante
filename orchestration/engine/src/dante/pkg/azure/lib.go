// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package azure provides Azure client functionality and utilities for Dante.
// It manages Azure credentials and provides methods for interacting with Azure services.
package azure

import (
	"context"
	"fmt"
	"os"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	types "github.com/nvidia/dante/src/dante/pkg/azure/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type Client interface {
	ResourceGroupExists(ctx context.Context, resourceGroupName string) (bool, error)
	DeleteResourceGroup(ctx context.Context, resourceGroupName string) error
	EnsureResourceProviders(ctx context.Context) error
	CountAZVCPUs(ctx context.Context, req CountAZVCPUsRequest) (CountAZVCPUsResponse, error)
	GetVMTypeCoreCount(ctx context.Context, req GetVMTypeCoreCountRequest) (GetVMTypeCoreCountResponse, error)
}

type client struct {
	conf types.Config
}

func (c client) loginWithServicePrincipal() error {
	// Login with service principal
	loginCmd := dante_exec.Command("az", "login",
		"--service-principal",
		"--tenant", c.conf.TenantID,
		"--username", c.conf.ClientID,
		"--password", c.conf.ClientSecret)

	if output, err := loginCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to login with service principal: %w, output: %s", err, string(output))
	}

	// Set subscription
	subCmd := dante_exec.Command("az", "account", "set", "--subscription", c.conf.SubscriptionID)
	if output, err := subCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to set subscription: %w, output: %s", err, string(output))
	}

	return nil
}

func NewClient(conf types.Config) Client {
	// Set environment variables for Azure authentication
	if conf.TenantID != "" {
		os.Setenv("AZURE_TENANT_ID", conf.TenantID)
	}
	if conf.SubscriptionID != "" {
		os.Setenv("AZURE_SUBSCRIPTION_ID", conf.SubscriptionID)
	}
	if conf.Location != "" {
		os.Setenv("AZURE_LOCATION", conf.Location)
	}
	if conf.ResourceGroup != "" {
		os.Setenv("AZURE_RESOURCE_GROUP", conf.ResourceGroup)
	}
	if conf.ClientID != "" {
		os.Setenv("AZURE_CLIENT_ID", conf.ClientID)
	}
	if conf.ClientSecret != "" {
		os.Setenv("AZURE_CLIENT_SECRET", conf.ClientSecret)
	}

	base := client{
		conf: conf,
	}

	// Attempt to login with service principal if credentials are provided
	if conf.TenantID != "" && conf.ClientID != "" && conf.ClientSecret != "" {
		if err := base.loginWithServicePrincipal(); err != nil {
			// Log the error but don't fail - the SDK authentication might still work
			log.Warn(fmt.Sprintf("Failed to login with service principal: %v", err))
		}
	}

	if dante_exec.DefaultExecMode == "dry-run" {
		return mockClient{live: base}
	}
	return base
}

func (c client) newCredential() (*azidentity.ClientSecretCredential, error) {
	cred, err := azidentity.NewClientSecretCredential(
		c.conf.TenantID,
		c.conf.ClientID,
		c.conf.ClientSecret,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create credential: %w", err)
	}
	return cred, nil
}
