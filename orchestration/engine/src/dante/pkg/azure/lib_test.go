// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package azure

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	types "github.com/nvidia/dante/src/dante/pkg/azure/types"
)

func checkAzureEnvVars(t *testing.T) {
	if os.Getenv("AZURE_TENANT_ID") == "" || os.Getenv("AZURE_SUBSCRIPTION_ID") == "" {
		t.Skip("Skipping test due to missing required Azure environment variables")
	}
}

func TestNewClient(t *testing.T) {
	checkAzureEnvVars(t)

	// Save original env vars

	origTenantID := os.Getenv("AZURE_TENANT_ID")
	origSubscriptionID := os.Getenv("AZURE_SUBSCRIPTION_ID")

	// Clean up env vars after test
	defer func() {

		os.Setenv("AZURE_TENANT_ID", origTenantID)
		os.Setenv("AZURE_SUBSCRIPTION_ID", origSubscriptionID)
	}()

	// Clear env vars for test

	os.Unsetenv("AZURE_TENANT_ID")
	os.Unsetenv("AZURE_SUBSCRIPTION_ID")

	conf := types.Config{
		TenantID:       "test-tenant-id",
		SubscriptionID: "test-subscription-id",
	}

	cli := NewClient(conf)
	live, ok := cli.(client)
	assert.True(t, ok)

	assert.Equal(t, conf, live.conf)
	assert.Equal(t, "test-tenant-id", os.Getenv("AZURE_TENANT_ID"))
	assert.Equal(t, "test-subscription-id", os.Getenv("AZURE_SUBSCRIPTION_ID"))
}

func TestNewCredential(t *testing.T) {
	checkAzureEnvVars(t)
	cli := NewClient(types.Config{})
	live, ok := cli.(client)
	assert.True(t, ok)
	cred, err := live.newCredential()
	assert.NoError(t, err)
	assert.NotNil(t, cred)
}
