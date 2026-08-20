// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestKubernetesStatusProxyDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	client := NewRemoteClient(nil, "")
	assert.NilError(t, client.StartKubernetesStatusProxy(KubernetesStatusProxyRequest{}))
	assert.NilError(t, client.StopKubernetesStatusProxy(KubernetesStatusProxyRequest{}))
}

func TestStopKubernetesStatusProxyRejectsInvalidPort(t *testing.T) {
	err := NewRemoteClient(nil, "").StopKubernetesStatusProxy(KubernetesStatusProxyRequest{Port: 70000})
	assert.ErrorContains(t, err, "port")
}

func TestKubernetesStatusProxyStopScriptUsesConfiguredPort(t *testing.T) {
	script := kubernetesStatusProxyStopScript(18002)

	assert.Assert(t, strings.Contains(script, "port=18002"))
	assert.Assert(t, strings.Contains(script, `*"kubectl"*"proxy"*"--port=${port}"*`))
}

func TestKubernetesStatusProxyRejectsInvalidPort(t *testing.T) {
	err := NewRemoteClient(nil, "").StartKubernetesStatusProxy(KubernetesStatusProxyRequest{Port: 70000})
	assert.ErrorContains(t, err, "port")
}
