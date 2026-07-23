// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"testing"

	"gotest.tools/v3/assert"
)

func TestVCPUCount(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	vcpus, err := c.CountVCPUs(context.Background(), CountVCPUsRequest{})
	assert.NilError(t, err)

	assert.Assert(t, len(vcpus.FamilyCounts) > 0)
}

func TestVCPUCountInstances(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	vcpus, err := c.GetInstanceTypeCoreCount(context.Background(), GetInstanceTypeCoreCountRequest{
		DisableCacheUsage: true,
	})
	assert.NilError(t, err)
	t.Logf("Core totals: %+v\n", vcpus.InstanceTypeCoreCounts)

	assert.Equal(t, vcpus.InstanceTypeCoreCounts["g5.4xlarge"], int32(16))
}

func TestVCPUCountInstancesCached(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	vcpus, err := c.GetInstanceTypeCoreCount(context.Background(), GetInstanceTypeCoreCountRequest{
		DisableCacheUsage: false,
	})
	assert.NilError(t, err)
	t.Logf("Core totals: %+v\n", vcpus.InstanceTypeCoreCounts)

	assert.Equal(t, vcpus.InstanceTypeCoreCounts["g5.4xlarge"], int32(16))
}
