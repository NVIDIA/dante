// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestStratumSIMManifestDefinesSingleSecureServiceBackedInstance(t *testing.T) {
	req := normalizeStratumSIMRequest(StratumSIMRequest{
		Image: "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
	})
	manifest, err := stratumSIMManifest(req)
	assert.NilError(t, err)
	text := string(manifest)

	for _, expected := range []string{
		"name: stratumsim", "namespace: stratumsim", "replicas: 1",
		"image: spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		"imagePullPolicy: IfNotPresent", `host: "0.0.0.0"`, "port: 8088",
		"path: /api/v1/health", "runAsNonRoot: true", "runAsUser: 10001",
		"fsGroup: 10001", "allowPrivilegeEscalation: false", "protocol: UDP", "emptyDir: {}",
	} {
		assert.Assert(t, strings.Contains(text, expected), expected)
	}
}

func TestStratumSIMManifestURLUsesSparkRegistry(t *testing.T) {
	url, host, err := stratumSIMManifestURL("spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64", true)
	assert.NilError(t, err)
	assert.Equal(t, host, "spark-devtech2:5000")
	assert.Equal(t, url, "http://spark-devtech2:5000/v2/dante/stratumsim/manifests/v0.2.0-rc10-arm64")
}

func TestStratumSIMEndpointForwardUsesServiceAndHealthPath(t *testing.T) {
	spec := stratumSIMEndpointForwardSpec(normalizeStratumSIMEndpointForwardRequest(StratumSIMEndpointForwardRequest{}))
	script := endpointForwardStartShell(spec, true)

	assert.Equal(t, spec.namespace, "stratumsim")
	assert.Equal(t, spec.resource, "svc/stratumsim")
	assert.Equal(t, spec.localPort, 18089)
	assert.Assert(t, strings.Contains(script, `health_path='/api/v1/health'`))
	assert.Assert(t, strings.Contains(script, `--address 127.0.0.1`))
}

func TestDeployAndDestroyStratumSIMSupportDryRun(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	client := NewRemoteClient(nil, "/tmp/kubeconfig")

	result, err := client.DeployStratumSIM(StratumSIMRequest{
		Image:            "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		RegistryInsecure: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.InClusterEndpoint, "http://stratumsim.stratumsim.svc.cluster.local:8088")
	assert.NilError(t, client.StartStratumSIMEndpointForward(StratumSIMEndpointForwardRequest{}))
	assert.NilError(t, client.StopStratumSIMEndpointForward(StratumSIMEndpointForwardRequest{}))
	destroyed, err := client.DestroyStratumSIM(DestroyStratumSIMRequest{Confirm: true})
	assert.NilError(t, err)
	assert.Assert(t, destroyed.Removed)
}

func TestCheckStratumSIMHealthRequiresLoopbackAndHealthyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, req.URL.Path, "/api/v1/health")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	assert.NilError(t, NewClient("").CheckStratumSIMHealth(server.URL, 0))
	assert.ErrorContains(t, NewClient("").CheckStratumSIMHealth("http://example.com:8088", 0), "loopback")
}
