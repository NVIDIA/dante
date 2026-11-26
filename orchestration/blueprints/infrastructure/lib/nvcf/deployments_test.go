// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"os"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestGetDeployment(t *testing.T) {
	functionID := os.Getenv("NVCF_FUNCTION_ID")
	if functionID == "" {
		t.Skip("NVCF_FUNCTION_ID not passed, skipping...")
	}
	versionID := os.Getenv("NVCF_VERSION_ID")
	if versionID == "" {
		t.Skip("NVCF_VERSION_ID not passed, skipping...")
	}

	// Set NGC mode for deployment operations
	nvcfConfigNGC := nvcfConfig
	nvcfConfigNGC.Mode = "ngc"
	c := NewClient(nvcfConfigNGC, ngcConfig, tasks.WorkflowResults{})
	out, err := c.GetDeployment(GetDeploymentRequest{
		FunctionID: functionID,
		VersionID:  versionID,
	})
	assert.NilError(t, err)
	t.Logf("%+v\n", out)
}
