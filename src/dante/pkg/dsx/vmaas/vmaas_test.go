// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestKamajiValuesRenderFromPins(t *testing.T) {
	values, err := kamajiValues(KamajiRequest{}.withDefaults())
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(values, "DANTE_"))
	assert.Assert(t, strings.Contains(values, "repository: "+KamajiImageRepo))
	assert.Assert(t, strings.Contains(values, "tag: "+KamajiImageTag))
	assert.Assert(t, strings.Contains(values, "tag: "+KamajiCfsslTag))
	assert.Assert(t, strings.Contains(values, "storageClassName: local-path"))
	assert.Assert(t, strings.Contains(values, "name: "+KamajiDataStore))
	// The chart's 100Mi default limit OOM-kills the operator; dsx-sbom and
	// dante both remove the limits.
	assert.Assert(t, strings.Contains(values, "\nresources: null\n"))
	// No control-plane affinity in the rendered values (comments excepted):
	// a single-node MicroK8s lab has no such label.
	for _, line := range strings.Split(values, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		assert.Assert(t, !strings.Contains(line, "node-role.kubernetes.io"), line)
	}
}

func TestRenderPrefersLongestPlaceholder(t *testing.T) {
	for i := 0; i < 50; i++ { // map order is random; must be stable every time
		out, err := render("a: DANTE_TENANT_NAME\nb: DANTE_TENANT_NAMESPACE\n",
			map[string]string{"DANTE_TENANT_NAME": "tenant", "DANTE_TENANT_NAMESPACE": "ns"})
		assert.NilError(t, err)
		assert.Equal(t, out, "a: tenant\nb: ns\n")
	}
}

func TestRenderRefusesUnrenderedPlaceholder(t *testing.T) {
	_, err := render("a: DANTE_MISSING_KEY\n", map[string]string{"DANTE_OTHER": "x"})
	assert.ErrorContains(t, err, "DANTE_MISSING_KEY")
}

func TestTenantControlPlaneManifestPinnedAddress(t *testing.T) {
	manifest, err := tenantControlPlaneManifest(TenantControlPlaneRequest{TenantAPIIP: "192.0.2.10", Replicas: 3})
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(manifest, "DANTE_"))
	assert.Assert(t, strings.Contains(manifest, `metallb.universe.tf/loadBalancerIPs: "192.0.2.10"`))
	assert.Assert(t, strings.Contains(manifest, "address: 192.0.2.10"))
	assert.Assert(t, strings.Contains(manifest, "certSANs:\n      - 192.0.2.10"))
	assert.Assert(t, strings.Contains(manifest, "replicas: 3"))
	assert.Assert(t, strings.Contains(manifest, "version: "+DefaultKubernetesVersion))
	assert.Assert(t, strings.Contains(manifest, "serviceCidr: "+DefaultServiceCIDR))
	assert.Assert(t, strings.Contains(manifest, "podCidr: "+DefaultPodCIDR))
	assert.Assert(t, strings.Contains(manifest, "dataStore: "+KamajiDataStore))
	assert.Assert(t, strings.Contains(manifest, "namespace: "+DefaultTenantNamespace))
	// Bootstrap-chart shape kept: konnectivity DaemonSet agent on hostNetwork.
	assert.Assert(t, strings.Contains(manifest, "mode: DaemonSet"))
	assert.Assert(t, strings.Contains(manifest, "hostNetwork: true"))
}

func TestTenantControlPlaneManifestDynamicAddress(t *testing.T) {
	manifest, err := tenantControlPlaneManifest(TenantControlPlaneRequest{})
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(manifest, "DANTE_"))
	assert.Assert(t, strings.Contains(manifest, "annotations:\n          {}"))
	assert.Assert(t, !strings.Contains(manifest, "address:"))
	assert.Assert(t, strings.Contains(manifest, "certSANs:\n      []"))
	assert.Assert(t, strings.Contains(manifest, "replicas: 1"))
}

func TestTenantControlPlaneManifestRejectsBadIP(t *testing.T) {
	_, err := tenantControlPlaneManifest(TenantControlPlaneRequest{TenantAPIIP: "not-an-ip"})
	assert.ErrorContains(t, err, "not an IP address")
}

func TestScriptsParse(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	for name, script := range map[string]string{
		"kamajiReady":        kamajiReadyScript,
		"tenantResources":    tenantResourcesScript,
		"tenantControlPlane": tenantControlPlaneScript,
		"mirrorKubeconfig":   mirrorKubeconfigScript,
		"validateBootstrap":  validateBootstrapScript,
	} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
}

func TestScriptContracts(t *testing.T) {
	// Readiness markers the Go side parses.
	assert.Assert(t, strings.Contains(tenantControlPlaneScript, "echo \"DANTE_TCP_ENDPOINT=${endpoint}\""))
	assert.Assert(t, strings.Contains(tenantControlPlaneScript, "echo \"DANTE_TCP_KUBECONFIG_SECRET=${secret}\""))
	// deploy-kamaji does not trust a completed rollout alone.
	assert.Assert(t, strings.Contains(kamajiReadyScript, "restartCount"))
	// Every wait has a bounded failure with diagnostics.
	for _, script := range []string{kamajiReadyScript, tenantControlPlaneScript, tenantResourcesScript} {
		assert.Assert(t, strings.Contains(script, "POSTCONDITION FAILED"))
	}
	// The mirror keeps every kubeconfig key and records provenance.
	assert.Assert(t, strings.Contains(mirrorKubeconfigScript, `"data": data`))
	assert.Assert(t, strings.Contains(mirrorKubeconfigScript, "dante.nvidia.com/mirrored-from"))
	// Pull secret has the NGC shape.
	assert.Assert(t, strings.Contains(tenantResourcesScript, "--docker-username='$oauthtoken'"))
	assert.Assert(t, strings.Contains(tenantResourcesScript, "--docker-server=nvcr.io"))
	assert.Equal(t, KubeconfigSecretName(DefaultTenantName), "tenant-admin-kubeconfig")
	assert.Equal(t, markerValue("x\nDANTE_TCP_ENDPOINT=10.0.0.1:6443\n", "DANTE_TCP_ENDPOINT"), "10.0.0.1:6443")
}
