// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestListContainerRegistries(t *testing.T) {
	if ngcConfig.APIKey == "" {
		t.Skip("Skipping test - required environment variables not set")
	}

	// Use NGC mode for container registry operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	client := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})

	resp, err := client.ListContainerRegistries()
	assert.NilError(t, err, "ListContainerRegistries should not return an error")
	assert.Assert(t, resp != nil, "ListContainerRegistries response should not be nil")

	t.Logf("Found %d container registries:", len(resp.Registries))
	for _, reg := range resp.Registries {
		t.Logf("  - %s (URL: %s, ID: %s)", reg.Name, reg.URL, reg.ID)
	}
}

func TestAddContainerRegistry(t *testing.T) {
	if ngcConfig.APIKey == "" {
		t.Skip("Skipping test - required environment variables not set")
	}

	// Use NGC mode for container registry operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	client := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})

	err := client.AddContainerRegistry(AddContainerRegistryRequest{
		Name:     "dante-test-registry",
		URL:      "dante-test.example.com",
		Username: "test-user",
		Password: "test-password",
	})
	assert.NilError(t, err, "AddContainerRegistry should not return an error")
	t.Log("Successfully added container registry")

	// Verify it shows up in the list
	resp, err := client.ListContainerRegistries()
	assert.NilError(t, err, "ListContainerRegistries should not return an error")
	assert.Assert(t, resp != nil, "ListContainerRegistries response should not be nil")

	found := false
	for _, reg := range resp.Registries {
		t.Logf("  - %s (URL: %s, ID: %s)", reg.Name, reg.URL, reg.ID)
		if reg.URL == "dante-test.example.com" {
			found = true
		}
	}
	assert.Assert(t, found, "Newly added registry should appear in the list")
}
