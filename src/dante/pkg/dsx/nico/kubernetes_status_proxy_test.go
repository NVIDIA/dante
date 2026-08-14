// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestKubernetesStatusProxyDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	client := NewRemoteClient(nil, "")
	assert.NilError(t, client.StartKubernetesStatusProxy(KubernetesStatusProxyRequest{}))
	assert.NilError(t, client.StopKubernetesStatusProxy())
}

func TestKubernetesStatusProxyRejectsInvalidPort(t *testing.T) {
	err := NewRemoteClient(nil, "").StartKubernetesStatusProxy(KubernetesStatusProxyRequest{Port: 70000})
	assert.ErrorContains(t, err, "port")
}
