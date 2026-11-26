// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestNewClientDryRunPortForwardDoesNotWaitForLivePort(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)
	assert.NilError(t, c.PortForward(context.Background(), PortForwardRequest{
		Resource:   "service/kit-clusterip-0",
		Namespace:  "omni-streaming",
		LocalPort:  49100,
		RemotePort: 443,
	}))
}

func TestNewClientDryRunExecReturnsDefaultJSONForJSONRequests(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec("get", "pods", "-o", "json", "-n", "gpu-operator")
	assert.NilError(t, err)
	assert.Equal(t, string(out), "{}")
}

func TestNewClientDryRunNodeExecReturnsDefaultJSONForJSONRequests(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec("get", "nodes", "-o", "json")
	assert.NilError(t, err)
	assert.Equal(t, string(out), "{}")
}

func TestNewClientDryRunListPodsReturnsSyntheticPodData(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	pods, err := c.ListPods("gpu-operator")
	assert.NilError(t, err)
	assert.Equal(t, len(pods), 1)
	assert.Equal(t, pods[0].Metadata.Namespace, "gpu-operator")
	assert.Equal(t, pods[0].Metadata.Name, "dry-run-pod")

	status, err := c.GetPodStatus("gpu-operator", "dry-run-pod")
	assert.NilError(t, err)
	assert.Equal(t, status, "Running")
}

func TestNewClientDryRunGetNodesReturnsSyntheticNodeData(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	nodes, err := c.GetNodes()
	assert.NilError(t, err)
	assert.Equal(t, len(nodes.Items), 1)
	assert.Equal(t, nodes.Items[0].Metadata.Name, "dry-run-gpu-node")
	assert.Equal(t, nodes.Items[0].Metadata.Labels["node-type"], "gpu")
	assert.Equal(t, nodes.Items[0].Metadata.Labels["nvidia.com/cuda.driver-version.full"], "535.183.06")
}

func TestNewClientDryRunGetNodesWithLabelsFiltersBySelector(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	nodes, err := c.GetNodesWithLabels(GetNodesWithLabelsRequest{
		LabelSelector: "NodeGroup=gpu",
	})
	assert.NilError(t, err)
	assert.Equal(t, len(nodes.Items), 1)

	nodes, err = c.GetNodesWithLabels(GetNodesWithLabelsRequest{
		LabelSelector: "NodeGroup=cpu",
	})
	assert.NilError(t, err)
	assert.Equal(t, len(nodes.Items), 0)
}

func TestNewClientDryRunExecProvidesOpenBaoAndAPIKeyOutputs(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec(
		"get", "secret", "openbao-server-root-token",
		"-n", "vault-system",
		"-o", "'jsonpath={.data.root_token}'",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(out), "ZHJ5LXJ1bi1vcGVuYmFvLXJvb3QtdG9rZW4=")

	out, _, err = c.Exec(
		"exec", "openbao-server-0",
		"-c", "openbao",
		"-n", "vault-system",
		"--",
		"env", "BAO_TOKEN=dry-run-openbao-root-token",
		"bao", "write", "-f", "services/nvcf-api/jwt/sign/nvcf-api-admin",
	)
	assert.NilError(t, err)
	assert.Assert(t, len(out) > 0)

	out, _, err = c.Exec(
		"run", "generate-api-key-dry-run",
		"--image=nvcr.io/test/alpine-k8s:1.30.12",
		"--rm", "-i", "--restart=Never", "--quiet",
		"-n", "api-keys",
		"--overrides", "{\"spec\":{\"imagePullSecrets\":[{\"name\":\"nvcr-creds\"}]}}",
		"--",
		"curl", "-s", "-X", "POST",
		"http://api-keys.api-keys.svc.cluster.local:8080/v1/keys",
		"--header", "'Content-Type: application/json'",
		"--data", "{\"description\":\"dry-run\"}",
	)
	assert.NilError(t, err)
	assert.Assert(t, len(out) > 0)
}

func TestNewClientDryRunExecProvidesGatewayAddress(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec(
		"get", "gateway", "nvcf-gateway",
		"-n", "envoy-gateway-system",
		"-o", "jsonpath={.status.addresses[0].value}",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(out), "localhost")
}

func TestNewClientDryRunExecProvidesLoadBalancerHostnameAndIP(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec(
		"get", "svc", "gdn-streaming-lb",
		"-n", "default",
		"-o", "jsonpath={.status.loadBalancer.ingress[0].hostname}",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(out), "localhost")

	out, _, err = c.Exec(
		"get", "svc", "gdn-streaming-lb",
		"-n", "default",
		"-o", "jsonpath={.status.loadBalancer.ingress[0].ip}",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(out), "127.0.0.1")
}

func TestNewClientDryRunExecProvidesNamespaceServiceAndEndpoints(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient()
	assert.NilError(t, err)

	out, _, err := c.Exec("get", "namespace", "nvca-system")
	assert.NilError(t, err)
	assert.Assert(t, len(out) > 0)

	out, _, err = c.Exec("get", "service", "nvca", "-n", "nvca-system")
	assert.NilError(t, err)
	assert.Assert(t, len(out) > 0)

	out, _, err = c.Exec("get", "endpoints", "nvca", "-n", "nvca-system", "-o", "jsonpath={.subsets[*].addresses[*].ip}")
	assert.NilError(t, err)
	assert.Equal(t, string(out), "127.0.0.1")
}

func TestNormalizeFlagsForRecordDockerRegistrySecretOrdering(t *testing.T) {
	flags := []string{
		"create", "secret", "docker-registry", "nvcr-creds",
		"--dry-run=client",
		"-o", "json",
		"--docker-username='$oauthtoken'",
		"--docker-password='secret'",
		"--docker-server='nvcr.io'",
		"-n", "ucc",
	}

	normalized := normalizeFlagsForRecord(flags)
	joined := strings.Join(normalized, " ")

	first := strings.Index(joined, "--docker-password='secret'")
	second := strings.Index(joined, "--docker-server='nvcr.io'")
	third := strings.Index(joined, "--docker-username='$oauthtoken'")
	ns := strings.Index(joined, " -n ucc")

	assert.Assert(t, first >= 0)
	assert.Assert(t, second > first)
	assert.Assert(t, third > second)
	assert.Assert(t, ns > third)
}
