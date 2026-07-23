// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"testing"

	"gotest.tools/v3/assert"
)

func TestVPCCount(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	vpcs, err := c.CountVPCs(context.Background(), CountVPCsRequest{})
	assert.NilError(t, err)

	assert.Assert(t, vpcs.Count > 0)
}
