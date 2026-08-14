// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestEndpointForwardShellOwnsProcessGroupAndBoundsReadinessProbe(t *testing.T) {
	script := endpointForwardShell("nico-rest", 18388, "nico-rest", "svc/nico-rest-api", 8388)

	assert.Assert(t, strings.Contains(script, "nohup setsid microk8s kubectl"))
	assert.Assert(t, strings.Contains(script, "curl --silent --show-error --max-time 2"))
	assert.Assert(t, strings.Contains(script, `kill -- "-${forward_pid}"`))
}

func TestStartRESTEndpointForwardsDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	err := NewRemoteClient(nil, "/home/devtech1/.kube/config").StartRESTEndpointForwards(RESTEndpointForwardRequest{KeycloakEnabled: true})
	assert.NilError(t, err)
}

func TestStartRESTEndpointForwardsRejectsInvalidPort(t *testing.T) {
	err := NewRemoteClient(nil, "").StartRESTEndpointForwards(RESTEndpointForwardRequest{RESTPort: 70000})
	assert.ErrorContains(t, err, "REST endpoint forward port")
}

func TestNormalizeRESTEndpointForwardsMatchesNICoServices(t *testing.T) {
	req := normalizeRESTEndpointForwardRequest(RESTEndpointForwardRequest{})

	assert.Equal(t, req.RESTNamespace, "nico-rest")
	assert.Equal(t, req.RESTService, "nico-rest-api")
	assert.Equal(t, req.RESTServicePort, 8388)
	assert.Equal(t, req.TemporalNamespace, "temporal")
	assert.Equal(t, req.TemporalService, "temporal-web")
	assert.Equal(t, req.TemporalServicePort, 8080)
	assert.Equal(t, req.KeycloakNamespace, "nico-rest")
	assert.Equal(t, req.KeycloakService, "keycloak")
	assert.Equal(t, req.KeycloakServicePort, 8082)
}

func TestStopRESTEndpointForwardsDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })

	assert.NilError(t, NewRemoteClient(nil, "").StopRESTEndpointForwards())
}
