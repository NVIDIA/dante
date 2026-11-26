// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rest

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestNICoLocalForwardRequestUsesConfiguredPorts(t *testing.T) {
	req := nicoLocalForwardRequest(tasks.VisualizerHTTPProxyConfig{
		LocalHost: "127.0.0.1", LocalPort: 18388, RemotePort: 28388,
	})

	assert.Equal(t, req.LocalHost, "127.0.0.1")
	assert.Equal(t, req.LocalPort, 18388)
	assert.Equal(t, req.RemoteHost, "127.0.0.1")
	assert.Equal(t, req.RemotePort, 28388)
}
