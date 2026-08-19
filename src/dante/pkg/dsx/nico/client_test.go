// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestConfigureResolvesConventionalPaths(t *testing.T) {
	root := t.TempDir()
	assert.NilError(t, os.MkdirAll(filepath.Join(root, "helm"), 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(root, "helm", "Chart.yaml"), []byte("apiVersion: v2\n"), 0o644))

	result, err := NewClient("").Configure(ConfigureRequest{SourcePath: root})
	assert.NilError(t, err)
	assert.Equal(t, result.Paths.Core, filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml"))
	assert.Equal(t, result.Paths.Flow, filepath.Join(root, "helm", "charts", "nico-flow", "values.yaml"))
}

func TestConfigureRejectsNonNicoCheckout(t *testing.T) {
	_, err := NewClient("").Configure(ConfigureRequest{SourcePath: t.TempDir()})
	assert.ErrorContains(t, err, "helm/Chart.yaml")
}

func TestBootstrapRESTDryRunUsesUnifiedAssets(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	root := t.TempDir()
	for _, path := range []string{
		"rest-api/scripts/gen-site-ca.sh",
		"rest-api/temporal-helm/temporal/Chart.yaml",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		assert.NilError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		assert.NilError(t, os.WriteFile(full, []byte("test\n"), 0o644))
	}
	_, err := NewClient("").BootstrapREST(RESTBootstrapRequest{SourcePath: root, KeycloakEnabled: true})
	assert.NilError(t, err)
}

func TestDeployRESTDryRunKeepsOriginalValuesPath(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	root := t.TempDir()
	chart := filepath.Join(root, "chart")
	assert.NilError(t, os.MkdirAll(chart, 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: nico-rest\nversion: 0.1.0\n"), 0o644))
	values := filepath.Join(root, "values.yaml")
	assert.NilError(t, os.WriteFile(values, []byte("global:\n  image:\n    tag: test\n"), 0o644))

	result, err := NewClient("").DeployREST(RESTRequest{ChartRequest: ChartRequest{
		Name: "nico-rest", ChartPath: chart, Namespace: "nico-rest", ValuesPath: values,
	}})
	assert.NilError(t, err)
	assert.Equal(t, result.ValuesPath, values)
}

func TestMergeChartValuesPrecedence(t *testing.T) {
	values := mergeChartValues(
		map[string]any{
			"global.image.repository": "build/repository",
			"global.image.tag":        "build-tag",
		},
		map[string]any{
			"global": map[string]any{
				"image": map[string]any{
					"repository": "values-file/repository",
					"tag":        "values-file-tag",
				},
			},
		},
		map[string]any{"global.image.tag": "inline-tag"},
	)
	global := values["global"].(map[string]any)
	image := global["image"].(map[string]any)
	assert.Equal(t, image["repository"], "values-file/repository")
	assert.Equal(t, image["tag"], "inline-tag")
}

func TestHelmValuesFilesPutBuildDefaultsBeforeExplicitValues(t *testing.T) {
	args := helmValuesFileArguments(true, "/site/values.yaml", true)
	assert.DeepEqual(t, args, []string{
		"--values", `"${dante_default_values_file}"`,
		"--values", "/site/values.yaml",
		"--values", `"${dante_values_file}"`,
	})
}

func TestConfigureDevelopmentAuthDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	err := NewRemoteClient(nil, "/tmp/kubeconfig").ConfigureDevelopmentAuth(DevelopmentAuthRequest{
		Organization: "test-org", ClientID: "ncx-service", AdminUser: "admin", AdminPassword: "admin",
	})
	assert.NilError(t, err)
}

func TestConfigureDevelopmentAuthRejectsUnsafeOrganization(t *testing.T) {
	err := NewRemoteClient(nil, "/tmp/kubeconfig").ConfigureDevelopmentAuth(DevelopmentAuthRequest{
		Organization: "../test-org", ClientID: "ncx-service", AdminUser: "admin", AdminPassword: "admin",
	})
	assert.ErrorContains(t, err, "organization")
}

func TestRestartRESTAPIDryRun(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	assert.NilError(t, NewRemoteClient(nil, "/tmp/kubeconfig").RestartRESTAPI())
}

func TestDeployFlowDryRunSupportsDirectPodEndpoints(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	chart := filepath.Join(t.TempDir(), "chart")
	assert.NilError(t, os.MkdirAll(chart, 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: flow\nversion: 0.1.0\n"), 0o644))

	result, err := NewClient("").DeployFlow(FlowRequest{
		ChartRequest: ChartRequest{
			Name: "flow", ChartPath: chart, Namespace: "flow",
		},
		DirectPodEndpoints: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Release, "flow")
}

func TestResolveSiteUUIDDryRunIsStable(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	client := NewClient("")
	first, err := client.resolveSiteUUID("", "test-site", "ncx")
	assert.NilError(t, err)
	second, err := client.resolveSiteUUID("", "test-site", "ncx")
	assert.NilError(t, err)
	assert.Equal(t, first, second)
}

func TestFilteredEnvironmentRedactsDryRunSecrets(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	t.Setenv("REGISTRY_PULL_SECRET", "must-not-appear")
	environment := strings.Join(filteredEnvironment(true), "\n")
	assert.Assert(t, !strings.Contains(environment, "must-not-appear"))
	assert.Assert(t, strings.Contains(environment, "REGISTRY_PULL_SECRET=DRY_RUN_REDACTED"))
}

func TestDestroyReleaseRequiresConfirmation(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DestroyRelease(DestroyReleaseRequest{
		Phase: "flow", Release: "flow", Namespace: "flow",
	})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyClusterStateRequiresConfirmation(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DestroyClusterState(DestroyClusterStateRequest{})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyClusterStateRequiresRemoteClient(t *testing.T) {
	_, err := NewClient("").DestroyClusterState(DestroyClusterStateRequest{Confirm: true})
	assert.ErrorContains(t, err, "remote NICo client")
}

func TestDestroyClusterStateRejectsUnsafeInputsBeforeDryRun(t *testing.T) {
	previousMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previousMode })

	_, err := NewRemoteClient(nil, "").DestroyClusterState(DestroyClusterStateRequest{
		Confirm: true, SweepImage: "busybox;touch-bad",
	})
	assert.ErrorContains(t, err, "sweep_image")
	_, err = NewRemoteClient(nil, "").DestroyClusterState(DestroyClusterStateRequest{
		Confirm: true, LocalPathDirectory: "/opt/local path",
	})
	assert.ErrorContains(t, err, "local_path_directory")
}

func TestDestroyClusterStateDryRunReturnsVerifiedResult(t *testing.T) {
	previousMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previousMode })

	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyClusterState(DestroyClusterStateRequest{
		Confirm: true, WaitTimeoutSeconds: 601, SweepImage: "busybox",
		LocalPathDirectory: "/opt/local-path-provisioner",
	})
	assert.NilError(t, err)
	assert.Assert(t, result.Removed)
	assert.Assert(t, result.Verified)
	assert.Assert(t, result.CertManagerPreserved)
	assert.Assert(t, result.PersistentDataRemoved)
	assert.Assert(t, result.LocalPathProvisionerRemoved)
}

func TestDestroyClusterStateScriptHasStrictCleanupContract(t *testing.T) {
	script := buildDestroyClusterStateScript()
	for _, expected := range []string{
		"nico-rest-db-eso", "postgres-operator-pod", "nico-lpp-sweep",
		"target-leftovers=0", "persistentVolumeReclaimPolicy", "local-path-persistent",
		"sites.forge.nvidia.io", "externalsecret-validate", "vault-pki-config-reader",
		"_CM_NS_UID", "_CURRENT_CM_NS_UID", "DANTE_NICO_CLUSTER_STATE_VERIFIED=true",
		"_namespaced_objects", "__cluster__", "_SWEEP_PV_JSON", "_DEFAULT_NICO_EVENTS",
		`hostPath:{path:$root,type:"Directory"}`,
	} {
		assert.Assert(t, strings.Contains(script, expected), "deep cleanup script does not contain %q", expected)
	}
	for _, forbidden := range []string{
		"helm uninstall cert-manager", "delete namespace cert-manager", "microk8s reset",
		"rm -rf /opt/local-path-provisioner", "delete crd certificates.cert-manager.io",
		"DirectoryOrCreate", "_LIVE_PVS=\"$(kubectl get pv -o json | jq",
	} {
		assert.Assert(t, !strings.Contains(script, forbidden), "deep cleanup script contains forbidden operation %q", forbidden)
	}
}

func TestDestroyReleaseDryRunSupportsNamespaceCleanup(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyRelease(DestroyReleaseRequest{
		Phase: "flow", Release: "flow", Namespace: "flow",
		DeleteNamespace: true, Confirm: true,
	})
	assert.NilError(t, err)
	assert.Assert(t, result.Removed)
	assert.Assert(t, result.NamespaceRemoved)
}

func TestDestroyMachineATronRequiresConfirmation(t *testing.T) {
	_, err := NewRemoteClient(nil, "").DestroyMachineATron(DestroyMachineATronRequest{
		SourcePath: "/srv/nico",
	})
	assert.ErrorContains(t, err, "confirm: true")
	assert.ErrorContains(t, err, "simulation-only")
}

func TestDestroyMachineATronRequiresSourcePath(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	_, err := NewRemoteClient(nil, "").DestroyMachineATron(DestroyMachineATronRequest{Confirm: true})
	assert.ErrorContains(t, err, "source_path")
}

func TestDestroyMachineATronDryRunSupportsFullCleanup(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyMachineATron(DestroyMachineATronRequest{
		SourcePath:      "/srv/nico",
		Namespace:       "nico-mat-test",
		DeleteNamespace: true,
		Confirm:         true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "nico-mat-test")
	assert.Assert(t, result.Removed)
	assert.Assert(t, result.NamespaceRemoved)
}

func TestBuildDestroyMachineATronScriptIncludesCleanupAndNamespaceWait(t *testing.T) {
	script := buildDestroyMachineATronScript(DestroyMachineATronRequest{
		DeleteNamespace:        true,
		WaitTimeoutSeconds:     421,
		KeepDatabase:           true,
		KeepNicoCoreConfig:     true,
		KeepVaultCredential:    true,
		KeepDPFCustomResources: true,
	}, "/srv/nico/helm-prereqs/cleanup-machine-a-tron.sh", "nico-mat-test")
	for _, expected := range []string{
		"--yes", "--delete-namespace", "--keep-db", "--keep-nico-core-config",
		"--keep-vault-cred", "--keep-dpf-crs", "kubectl wait --for=delete",
		"namespace/'nico-mat-test'", "'421s'", "every state-bearing dependency are already absent",
		"helm list --all --all-namespaces --output json",
		"kubectl get namespaces --output json", "_mat_release_inventory=",
		"_mat_namespace_inventory=", "type == \"array\"", ".items | type == \"array\"",
	} {
		assert.Assert(t, strings.Contains(script, expected), "cleanup script does not contain %q", expected)
	}
	for _, forbidden := range []string{
		"! helm status nico-machine-a-tron", "! kubectl get namespace 'nico-mat-test'",
		"! kubectl get namespace nico-system", "! kubectl get namespace postgres",
		"! kubectl get namespace vault", "! kubectl get namespace dpf-operator-system",
	} {
		assert.Assert(t, !strings.Contains(script, forbidden), "already-clean shortcut contains unchecked absence probe %q", forbidden)
	}
}

func TestDestroyPrerequisitesRequiresSourcePath(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	_, err := NewRemoteClient(nil, "").DestroyPrerequisites(DestroyPrerequisitesRequest{Confirm: true})
	assert.ErrorContains(t, err, "source_path")
}

func TestDestroyRESTDryRunSupportsMissingOptionalCRDs(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })

	result, err := NewRemoteClient(nil, "/tmp/kubeconfig").DestroyREST(DestroyRESTRequest{
		Confirm: true, SourcePath: "/srv/nico/infra-controller-dante-lab",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Removed, true)
	assert.Equal(t, result.NamespaceRemoved, true)
}
