// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestGetStringsToMask(t *testing.T) {
	cfg := WorkflowConfig{}
	cfg.NGC.APIKey = "secret-ngc-key"
	cfg.NVCF.AdminToken = "secret-admin-token"
	cfg.AWS.AccessKeyID = "secret-aws-access-key"

	out := cfg.GetStringsToMask()

	assert.Assert(t, contains(out, "secret-ngc-key"))
	assert.Assert(t, contains(out, "secret-admin-token"))
	assert.Assert(t, contains(out, "secret-aws-access-key"))
}

func contains(ss []string, s string) bool {
	for _, item := range ss {
		if item == s {
			return true
		}
	}
	return false
}
