// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestParseSystemArtifacts(t *testing.T) {
	date := base64.StdEncoding.EncodeToString([]byte("2026-08-05T20:00:00Z\n"))
	pods := base64.StdEncoding.EncodeToString([]byte("NAMESPACE NAME STATUS\n"))
	files, err := parseSystemArtifacts(
		"ignored\nDANTE_NICO_SYSTEM_ARTIFACT=environment/date.txt:" + date +
			"\nDANTE_NICO_SYSTEM_ARTIFACT=microk8s/pods.txt:" + pods + "\n",
	)
	assert.NilError(t, err)
	assert.Equal(t, string(files["environment/date.txt"]), "2026-08-05T20:00:00Z\n")
	assert.Equal(t, string(files["microk8s/pods.txt"]), "NAMESPACE NAME STATUS\n")
}

func TestParseSystemArtifactsRejectsUnsafePath(t *testing.T) {
	_, err := parseSystemArtifacts("DANTE_NICO_SYSTEM_ARTIFACT=../secret:dGVzdA==\n")
	assert.ErrorContains(t, err, "invalid NICo system artifact record")
}

func TestCheckoutSourceDryRunRecordsRemoteOperation(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	result, err := NewClient().CheckoutSource(SourceCheckoutRequest{
		Repository: "https://github.com/NVIDIA/infra-controller.git",
		Revision:   "main", SourcePath: "/srv/nico/infra-controller",
		Update: true, IncludeSubmodules: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Revision, "main")
	assert.Equal(t, result.SourcePath, "/srv/nico/infra-controller")
}

func TestRenderRegistryConfigUsesExplicitHTTP(t *testing.T) {
	rendered := renderRegistryConfig(RegistryTrustRequest{Endpoint: "spark-devtech1:5000", Insecure: true})
	assert.Assert(t, strings.Contains(rendered, `"http://spark-devtech1:5000"`))
	assert.Assert(t, !strings.Contains(rendered, "insecure_skip_verify"))
}

func TestPrepareLabConfigRejectsHAReplicasOnTwoNodes(t *testing.T) {
	_, err := NewClient().PrepareLabConfig(LabConfigRequest{
		SourcePath:       "/unused",
		OutputPath:       "/unused-output",
		SchedulableNodes: 2,
		PostgresReplicas: 3,
		VaultReplicas:    1,
	})
	assert.ErrorContains(t, err, "requires explicit non-HA")
}

func TestPrepareLabConfigDryRunAcceptsExplicitLabNetwork(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().PrepareLabConfig(LabConfigRequest{
		SourcePath:           "/srv/nico/infra-controller",
		OutputPath:           "/srv/nico/infra-controller-dante-lab",
		ReplaceExisting:      true,
		SiteName:             "nico-spark1-lab",
		MetalLBInternalRange: "192.168.49.200-192.168.49.220",
		MetalLBExternalRange: "192.168.49.221-192.168.49.230",
		SchedulableNodes:     1,
		PostgresReplicas:     1,
		VaultReplicas:        1,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.SiteName, "nico-spark1-lab")
	assert.Equal(t, result.MetalLBExternalRange, "192.168.49.221-192.168.49.230")
}

func TestBuildImagesRejectsUnsupportedTarget(t *testing.T) {
	_, err := NewClient().BuildImages(BuildImagesRequest{Target: "bootstrap"})
	assert.ErrorContains(t, err, "images or images-all")
}

func TestNormalizeImageArchitecture(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "x86 uname", input: "x86_64\n", expected: "amd64"},
		{name: "ARM uname", input: "aarch64\n", expected: "arm64"},
		{name: "Docker amd64", input: "amd64", expected: "amd64"},
		{name: "Docker arm64", input: "arm64", expected: "arm64"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, err := normalizeImageArchitecture(test.input)
			assert.NilError(t, err)
			assert.Equal(t, actual, test.expected)
		})
	}
}

func TestNormalizeImageArchitectureRejectsUnsupportedArchitecture(t *testing.T) {
	_, err := normalizeImageArchitecture("riscv64\n")
	assert.ErrorContains(t, err, "unsupported remote architecture")
}

func TestBuildImagesRequiresDedicatedBuilder(t *testing.T) {
	_, err := NewClient().BuildImages(BuildImagesRequest{
		Target: "images", Registry: "spark:5000/nico", Tag: "test",
	})
	assert.ErrorContains(t, err, "builder name")
}

func TestBuildImagesDryRunUsesDetectedRemoteArchitecture(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().BuildImages(BuildImagesRequest{
		SourcePath:  "/srv/nico/infra-controller",
		Registry:    "spark:5000/nico",
		Tag:         "test",
		Target:      "images",
		BuilderName: "dante-nico-test",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Architecture, "remote")
}

func TestBuildImagesMakeArgsUseArchitectureOnlyForServiceImages(t *testing.T) {
	request := BuildImagesRequest{
		Registry: "spark:5000/nico", Tag: "test", CreateCoreAlias: true,
	}
	request.Target = "images"
	serviceArgs := strings.Join(buildImagesMakeArgs(request, "arm64"), " ")
	assert.Assert(t, strings.Contains(serviceArgs, "IMAGE_ARCHES=arm64"))

	request.Target = "images-all"
	allArgs := strings.Join(buildImagesMakeArgs(request, "arm64"), " ")
	assert.Assert(t, !strings.Contains(allArgs, "IMAGE_ARCHES="))
}

func TestConfigureRegistryTrustDryRunDoesNotCreateTargetDirectory(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	targetDir := filepath.Join(t.TempDir(), "not-created")

	_, err := NewClient().ConfigureRegistryTrust(RegistryTrustRequest{
		Endpoint:   "spark-devtech1:5000",
		Insecure:   true,
		TargetPath: filepath.Join(targetDir, "registries.yaml"),
	})
	assert.NilError(t, err)
	_, err = os.Stat(targetDir)
	assert.Assert(t, os.IsNotExist(err))
}

func TestDeployMicrok8sRejectsInvalidProxyMode(t *testing.T) {
	_, err := NewClient().DeployMicrok8s(Microk8sRequest{ProxyMode: "userspace"})
	assert.ErrorContains(t, err, "unsupported kube-proxy mode")
}

func TestDeployMicrok8sDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DeployMicrok8s(Microk8sRequest{
		InstallIfMissing:  true,
		Channel:           "1.32/stable",
		ProxyMode:         "iptables",
		EnableDNS:         true,
		EnableHostpath:    true,
		EnsureSchedulable: true,
		InsecureRegistries: []string{
			"spark-devtech1:5000",
		},
		KubeconfigPath: "/home/devtech1/.kube/config",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Channel, "1.32/stable")
	assert.Equal(t, result.ContainerRuntime, "containerd")
	assert.Equal(t, result.KubeconfigPath, "/home/devtech1/.kube/config")
	assert.Equal(t, result.Status, "dry-run")
}

func TestExportMicrok8sKubeconfigDryRunDoesNotWriteCredentials(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	outputPath := filepath.Join(t.TempDir(), "spark1-microk8s.yaml")

	result, err := NewClient().ExportMicrok8sKubeconfig(KubeconfigExportRequest{
		SudoPassword: "not-recorded",
		OutputPath:   outputPath,
	})

	assert.NilError(t, err)
	assert.Equal(t, result.OutputPath, outputPath)
	assert.Equal(t, result.CurrentContext, "microk8s")
	assert.Equal(t, result.Server, "https://127.0.0.1:16443")
	_, err = os.Stat(outputPath)
	assert.Assert(t, os.IsNotExist(err))
}

func TestKubeconfigMetadata(t *testing.T) {
	contextName, server, err := kubeconfigMetadata([]byte(`
apiVersion: v1
clusters:
  - cluster:
      server: https://192.168.7.198:16443
    name: microk8s-cluster
current-context: microk8s
`))

	assert.NilError(t, err)
	assert.Equal(t, contextName, "microk8s")
	assert.Equal(t, server, "https://192.168.7.198:16443")
}

func TestWritePrivateFileReplacesOutputWithOwnerOnlyPermissions(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "spark1-microk8s.yaml")
	assert.NilError(t, os.WriteFile(outputPath, []byte("old"), 0644))

	assert.NilError(t, writePrivateFile(outputPath, []byte("new")))

	content, err := os.ReadFile(outputPath)
	assert.NilError(t, err)
	assert.Equal(t, string(content), "new")
	info, err := os.Stat(outputPath)
	assert.NilError(t, err)
	assert.Equal(t, info.Mode().Perm(), os.FileMode(0600))
}

func TestDestroyMicrok8sRequiresConfirmation(t *testing.T) {
	_, err := NewClient().DestroyMicrok8s(DestroyMicrok8sRequest{Reset: true})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyRejectsUnsafeSourceRemovalPath(t *testing.T) {
	_, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, RemoveSource: true, SourcePath: "/",
	})
	assert.ErrorContains(t, err, "non-root absolute path")
}

func TestDestroyRequiresExactImageRepositoryPrefix(t *testing.T) {
	_, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, RemoveImages: true, ImageRepositoryPrefix: "spark:5000/nico*",
	})
	assert.ErrorContains(t, err, "exact image_repository_prefix")
}

func TestDestroyCleanRoomDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().Destroy(DestroyRequest{
		Confirm: true, SourcePath: "/home/devtech2/nico/infra-controller-fork",
		LabSourcePath: "/home/devtech2/nico/infra-controller-fork-dante-lab",
		RemoveSource:  true, RemoveImages: true,
		ImageRepositoryPrefix: "spark-devtech2:5000/nico", RemoveBuildCache: true,
		BuildCacheBuilder: "dante-nico-spark2",
		BuildCacheFilter:  "description~=nico|infra-controller",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.RemovedLabSource, true)
	assert.Equal(t, result.RemovedSource, true)
	assert.Equal(t, result.RemovedImages, 1)
	assert.Equal(t, result.PrunedBuildCache, true)
}

func TestDestroyMicrok8sDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DestroyMicrok8s(DestroyMicrok8sRequest{
		Confirm: true, Reset: true, RemoveSnap: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Reset, true)
	assert.Equal(t, result.SnapRemoved, true)
}

func TestDestroyRegistryRequiresNamedVolume(t *testing.T) {
	_, err := NewClient().DestroyRegistry(DestroyRegistryRequest{
		Confirm: true, Name: "nico-registry", RemoveDataVolume: true,
	})
	assert.ErrorContains(t, err, "requires data_volume")
}

func TestDestroyRegistryDryRunRemovesExplicitVolume(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })

	result, err := NewClient().DestroyRegistry(DestroyRegistryRequest{
		Confirm: true, Name: "nico-registry", DataVolume: "nico-registry-data", RemoveDataVolume: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Removed, true)
	assert.Equal(t, result.DataVolumeRemoved, true)
}
