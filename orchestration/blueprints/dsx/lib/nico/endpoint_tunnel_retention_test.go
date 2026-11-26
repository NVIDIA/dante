// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestRetainEndpointTunnelCleanupReplacesAndStopsOwnedGroup(t *testing.T) {
	const key = "test-ui-tunnels"
	StopRetainedEndpointTunnelCleanup(key)
	first, second := 0, 0
	RetainEndpointTunnelCleanup(key, func() { first++ })
	RetainEndpointTunnelCleanup(key, func() { second++ })
	assert.Equal(t, first, 1)
	assert.Equal(t, second, 0)
	StopRetainedEndpointTunnelCleanup(key)
	assert.Equal(t, second, 1)
	StopRetainedEndpointTunnelCleanup(key)
	assert.Equal(t, second, 1)
}
