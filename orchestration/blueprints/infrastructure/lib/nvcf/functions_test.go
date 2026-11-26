// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"fmt"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestFunctionLifecycle(t *testing.T) {
	// Skip if environment variables are not set (handled by TestMain)
	if ngcConfig.APIKey == "" {
		t.Skip("Skipping test - required environment variables not set")
	}

	// Create a client
	client := NewClient(nvcfConfig, ngcConfig, tasks.WorkflowResults{})

	// Generate a unique function name for this test
	functionName := fmt.Sprintf("dante-test-function-%d", time.Now().Unix())

	// Step 0: List functions first to verify our test function doesn't already exist
	t.Log("Listing functions to verify test function doesn't exist yet")
	initialListResp, err := client.ListFunctions(ListFunctionsRequest{})
	assert.NilError(t, err, "Initial ListFunctions should not return an error")
	assert.Assert(t, initialListResp != nil, "Initial ListFunctions response should not be nil")

	// Verify the function doesn't already exist
	for _, fn := range initialListResp.Functions {
		t.Logf("Initial function seen: %s", fn.Name)
		if fn.Name == functionName {
			t.Fatalf("Function with name %s already exists before test started", functionName)
		}
	}
	t.Logf("Verified function %s does not exist yet", functionName)

	// Step 1: Create a function
	t.Logf("Creating function: %s", functionName)
	createResp, err := client.CreateFunction(CreateFunctionRequest{
		StreamingFunctionName: functionName,
		InferenceURL:          "/v1/streaming",
		InferencePort:         49100,
		ControlServerPort:     8011,
		ContainerImage:        "nvcr.io/nvidia/omniverse/omni-dante-app:107.3.2-v25.9.9.0",
		ContainerEnv: []ContainerEnv{
			{Key: "TEST_VAR", Value: "test_value"},
			{Key: "NVDA_KIT_NVCF", Value: "true"},
		},
	})
	assert.NilError(t, err, "CreateFunction should not return an error")
	assert.Assert(t, createResp != nil, "CreateFunction response should not be nil")
	assert.Assert(t, createResp.FunctionID != "", "Function ID should not be empty")
	assert.Assert(t, createResp.VersionID != "", "Version ID should not be empty")

	functionID := createResp.FunctionID
	versionID := createResp.VersionID
	t.Logf("Created function ID: %s, version ID: %s", functionID, versionID)

	// Step 2: List functions and verify the created function exists
	t.Log("Listing functions to verify creation")
	listResp, err := client.ListFunctions(ListFunctionsRequest{})
	assert.NilError(t, err, "ListFunctions should not return an error")
	assert.Assert(t, listResp != nil, "ListFunctions response should not be nil")

	// Find the created function in the list
	functionFound := false
	for _, fn := range listResp.Functions {
		if fn.ID == functionID && fn.VersionID == versionID {
			functionFound = true
			assert.Equal(t, fn.Name, functionName, "Function name should match")
			t.Logf("Found created function in list: %s (status: %s)", fn.Name, fn.Status)
			break
		}
	}
	assert.Assert(t, functionFound, "Created function should be found in list")

	// Step 2.5: Deploy the function to verify CreateFunction worked properly
	t.Log("Deploying function to verify it was created correctly")
	err = client.DeployFunction(DeployFunctionRequest{
		FunctionID: functionID,
		VersionID:  versionID,
		Specs: []DeploymentSpecification{
			{
				GPU:          "L40S",
				InstanceType: "NCP.GPU.L40S_1x",
				MinInstances: 1,
				MaxInstances: 1,
				Clusters:     nil,
			},
		},
	})
	assert.NilError(t, err, "DeployFunction should not return an error")
	t.Log("Function deployment initiated successfully")

	// Wait for the deployment to complete
	t.Log("Waiting for function deployment to become ACTIVE")
	err = client.WaitForFunctionDeployment(functionID, versionID)
	assert.NilError(t, err, "WaitForFunctionDeployment should not return an error")
	t.Log("Function deployment completed successfully, CreateFunction verified")

	// Step 3: Delete the function
	t.Logf("Deleting function ID: %s, version ID: %s", functionID, versionID)
	deleteResp, err := client.DeleteFunction(DeleteFunctionRequest{
		FunctionID:        functionID,
		FunctionVersionID: versionID,
	})
	assert.NilError(t, err, "DeleteFunction should not return an error")
	assert.Assert(t, deleteResp != nil, "DeleteFunction response should not be nil")
	t.Log("Function deleted successfully")

	// Step 4: List functions again and verify the function is no longer present
	t.Log("Listing functions to verify deletion")
	listRespAfterDelete, err := client.ListFunctions(ListFunctionsRequest{})
	assert.NilError(t, err, "ListFunctions after delete should not return an error")
	assert.Assert(t, listRespAfterDelete != nil, "ListFunctions response should not be nil")

	// Verify the function is not in the list
	functionStillExists := false
	for _, fn := range listRespAfterDelete.Functions {
		if fn.ID == functionID && fn.VersionID == versionID {
			functionStillExists = true
			t.Logf("WARNING: Found deleted function still in list: %s (status: %s)", fn.Name, fn.Status)
			break
		}
	}
	assert.Assert(t, !functionStillExists, "Deleted function should not be found in list")
	t.Log("Verified function is no longer in the list")
}

func TestDeleteNonExistentFunction(t *testing.T) {
	// Skip if environment variables are not set (handled by TestMain)
	if ngcConfig.APIKey == "" {
		t.Skip("Skipping test - required environment variables not set")
	}

	// Create a client
	client := NewClient(nvcfConfig, ngcConfig, tasks.WorkflowResults{})

	// Try to delete a non-existent function (should be idempotent)
	t.Log("Attempting to delete non-existent function")
	deleteResp, err := client.DeleteFunction(DeleteFunctionRequest{
		FunctionID:        "non-existent-id",
		FunctionVersionID: "non-existent-version",
	})

	// Should not return an error (idempotent delete)
	assert.NilError(t, err, "DeleteFunction should not return an error for non-existent function")
	assert.Assert(t, deleteResp != nil, "DeleteFunction response should not be nil")
	t.Log("Idempotent delete succeeded for non-existent function")
}

func TestDeleteAllFunctions(t *testing.T) {
	// Skip if environment variables are not set (handled by TestMain)
	if ngcConfig.APIKey == "" {
		t.Skip("Skipping test - required environment variables not set")
	}

	// Create a client
	client := NewClient(nvcfConfig, ngcConfig, tasks.WorkflowResults{})

	// List all functions
	t.Log("Listing all functions")
	listResp, err := client.ListFunctions(ListFunctionsRequest{})
	assert.NilError(t, err, "ListFunctions should not return an error")
	assert.Assert(t, listResp != nil, "ListFunctions response should not be nil")

	if len(listResp.Functions) == 0 {
		t.Log("No functions to delete")
		return
	}

	t.Logf("Found %d function(s) to delete", len(listResp.Functions))

	// Delete each function
	deletedCount := 0
	errorCount := 0
	for _, fn := range listResp.Functions {
		t.Logf("Deleting function: %s (ID: %s, Version: %s)", fn.Name, fn.ID, fn.VersionID)
		deleteResp, err := client.DeleteFunction(DeleteFunctionRequest{
			FunctionID:        fn.ID,
			FunctionVersionID: fn.VersionID,
		})
		if err != nil {
			t.Logf("ERROR: Failed to delete function %s: %v", fn.Name, err)
			errorCount++
		} else {
			assert.Assert(t, deleteResp != nil, "DeleteFunction response should not be nil")
			t.Logf("Successfully deleted function: %s", fn.Name)
			deletedCount++
		}
	}

	t.Logf("Deletion complete: %d succeeded, %d failed", deletedCount, errorCount)

	// Verify all functions are deleted
	t.Log("Verifying all functions are deleted")
	finalListResp, err := client.ListFunctions(ListFunctionsRequest{})
	assert.NilError(t, err, "Final ListFunctions should not return an error")
	assert.Assert(t, finalListResp != nil, "Final ListFunctions response should not be nil")

	if len(finalListResp.Functions) > 0 {
		t.Logf("WARNING: %d function(s) still remain after deletion", len(finalListResp.Functions))
		for _, fn := range finalListResp.Functions {
			t.Logf("  Remaining function: %s (ID: %s, Version: %s, Status: %s)", fn.Name, fn.ID, fn.VersionID, fn.Status)
		}
	} else {
		t.Log("SUCCESS: All functions deleted")
	}
}
