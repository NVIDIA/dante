// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

func useDryRun(t *testing.T) {
	t.Helper()
	previousMode := dante_exec.DefaultExecMode
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = ""
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecordFile
	})
}

func TestRuntimePackagesIncludeARMBuildSupport(t *testing.T) {
	installed := make(map[string]bool, len(runtimePackages))
	for _, packageName := range runtimePackages {
		installed[packageName] = true
	}
	for _, required := range []string{"qemu-system-arm", "qemu-efi-aarch64", "qemu-user-static", "gcc-aarch64-linux-gnu"} {
		if !installed[required] {
			t.Errorf("runtime package set is missing %s", required)
		}
	}
}

func TestValidateWorkingDirectory(t *testing.T) {
	for _, valid := range []string{"/home/devtech1/nico-vm", "/opt/dante/nico-vm", "/var/lib/dante-nico-vm"} {
		got, err := validateWorkingDirectory(valid)
		if err != nil || got != valid {
			t.Fatalf("validateWorkingDirectory(%q) = %q, %v", valid, got, err)
		}
	}
	for _, invalid := range []string{"", ".", "relative/path", "/", "/home", "/home/devtech1", "/opt/nico\nvm"} {
		if _, err := validateWorkingDirectory(invalid); err == nil {
			t.Fatalf("validateWorkingDirectory(%q) unexpectedly succeeded", invalid)
		}
	}
}

func TestValidateRemotePath(t *testing.T) {
	got, err := validateRemotePath("remote_vm_source_path", "/home/ubuntu/src/vm/../vm")
	if err != nil || got != "/home/ubuntu/src/vm" {
		t.Fatalf("validateRemotePath() = %q, %v", got, err)
	}
	for _, invalid := range []string{"relative/vm", "/home/ubuntu/vm\nnext"} {
		if _, err := validateRemotePath("remote_vm_source_path", invalid); err == nil {
			t.Fatalf("validateRemotePath(%q) unexpectedly succeeded", invalid)
		}
	}
}

func TestManagedHostArchiveContainsSourceInputsOnly(t *testing.T) {
	archive, digest, err := managedHostArchive()
	if err != nil {
		t.Fatal(err)
	}
	if len(archive) == 0 || len(digest) != 64 {
		t.Fatalf("archive bytes = %d, digest = %q", len(archive), digest)
	}
	secondArchive, secondDigest, err := managedHostArchive()
	if err != nil {
		t.Fatal(err)
	}
	if secondDigest != digest || !bytes.Equal(secondArchive, archive) {
		t.Fatal("embedded NICo VM archive is not deterministic")
	}
	gzipReader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	defer gzipReader.Close()

	required := map[string]bool{
		"examples/nico-local/run.sh":                            false,
		"examples/nico-local/down.sh":                           false,
		"examples/nico-local/vm.yaml":                           false,
		"examples/nico-local/arm64-services.Dockerfile":         false,
		"examples/nico-local/build-arm64-nico.sh":               false,
		"examples/nico-local/build-pxe-artifacts.sh":            false,
		"examples/nico-local/cmd/nico-local-tftpd/main.go":      false,
		"examples/nico-local/bmc/Image.pkr.hcl":                 false,
		"examples/nico-local/dpu/Image.pkr.hcl":                 false,
		"examples/nico-local/dpu/vm-nico-scout.service":         false,
		"examples/nico-local/dpu/vm-nico-dhcp-server.service":   false,
		"examples/nico-local/dpu/vm-nico-agent-filesystem.conf": false,
		"examples/nico-local/k8s/networks.yaml":                 false,
		"examples/nico-e2e/images/dpu-agent/Dockerfile":         false,
		"examples/nico-e2e/images/dhcp-server/Dockerfile":       false,
	}
	contents := map[string]string{}
	tarReader := tar.NewReader(gzipReader)
	for {
		header, nextErr := tarReader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		name := header.Name
		if strings.HasSuffix(name, ".qcow2") || strings.Contains(name, "/output/") || strings.HasSuffix(name, "packer-manifest.json") {
			t.Fatalf("generated artifact embedded in DANTE: %s", name)
		}
		if _, ok := required[name]; ok {
			required[name] = true
		}
		if strings.HasSuffix(name, ".sh") && header.Mode&0o111 == 0 {
			t.Errorf("embedded script is not executable: %s", name)
		}
		if name == "examples/nico-local/run.sh" || name == "examples/nico-local/attach-nico.sh" ||
			name == "examples/nico-local/detach-nico.sh" || name == "examples/nico-local/vm.yaml" ||
			name == "examples/nico-local/dpu/Image.pkr.hcl" || name == "examples/nico-local/build-pxe-artifacts.sh" {
			content, readErr := io.ReadAll(tarReader)
			if readErr != nil {
				t.Fatal(readErr)
			}
			contents[name] = string(content)
		}
	}
	for name, found := range required {
		if !found {
			t.Errorf("required embedded asset is missing: %s", name)
		}
	}
	if !strings.Contains(contents["examples/nico-local/run.sh"], "stack build") {
		t.Error("deploy asset does not require a VM stack build")
	}
	for _, requiredContract := range []string{"build-arm64-nico.sh", "build-linux-arm64", "nico-dpu-bootstrap", "nico_flint_binary", "nico_scout_binary"} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset does not build required ARM DPU input %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/run.sh"], "microk8s enable multus") {
		t.Error("deploy asset does not own Multus installation")
	}
	if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], "snapshot_resource") ||
		!strings.Contains(contents["examples/nico-local/detach-nico.sh"], "restore_resource") {
		t.Error("Multus attachment assets do not capture and restore NICo state")
	}
	for _, requiredContract := range []string{"cloudimg-arm64.img", "qemu-system-aarch64", "nico_dpu_bootstrap_binary", "nico_flint_binary", "nico_scout_binary", `"vm.arch"       = "aarch64"`} {
		if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], requiredContract) {
			t.Errorf("DPU Packer asset is missing ARM boundary contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/build-pxe-artifacts.sh"], `"$example_dir/cmd/nico-local-tftpd/main.go"`) {
		t.Error("PXE artifact builder does not build the embedded TFTP helper directly")
	}
	var stack struct {
		Networks map[string]any `yaml:"networks"`
		VMs      map[string]any `yaml:"vms"`
	}
	if err := yaml.Unmarshal([]byte(contents["examples/nico-local/vm.yaml"]), &stack); err != nil {
		t.Fatal(err)
	}
	if len(stack.Networks) != 5 || len(stack.VMs) != 12 {
		t.Fatalf("embedded stack has %d networks and %d VMs, want 5 and 12", len(stack.Networks), len(stack.VMs))
	}
}

func TestInstallDryRun(t *testing.T) {
	useDryRun(t)
	result, err := NewClient(nil).Install(InstallRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		RuntimeUserID:    1001,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ready || result.VMBinaryPath != "/home/devtech1/nico/vm/bin/vm" || result.RuntimeUserID != 1001 ||
		result.VMBinarySource != "dry-run-unconfigured" || result.VMBinarySHA256 != "dry-run" || result.VMVersion != "dry-run" {
		t.Fatalf("unexpected install result: %#v", result)
	}
}

func TestInstallRejectsInvalidBinaryDigest(t *testing.T) {
	useDryRun(t)
	_, err := NewClient(nil).Install(InstallRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		VMBinarySHA256:   "not-a-sha256",
	})
	if err == nil || !strings.Contains(err.Error(), "64-character SHA-256") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInstallRejectsMultipleBinarySources(t *testing.T) {
	useDryRun(t)
	_, err := NewClient(nil).Install(InstallRequest{
		WorkingDirectory:   "/home/devtech1/nico/vm",
		RemoteVMBinaryPath: "/home/devtech1/vm",
		RemoteVMSourcePath: "/home/devtech1/src/vm",
	})
	if err == nil || !strings.Contains(err.Error(), "only one VM binary source") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLifecycleDryRun(t *testing.T) {
	useDryRun(t)
	client := NewClient(nil)
	deploy, err := client.Deploy(DeployRequest{
		WorkingDirectory:    "/home/devtech1/nico/vm",
		InfraControllerPath: "/home/devtech1/nico/infra-controller",
		HardwareShimPath:    "/home/devtech1/nico/nico-hardware-shim",
		KubeconfigPath:      "/home/devtech1/.kube/config",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !deploy.MultusAttached || deploy.VMCount != 12 || !strings.HasPrefix(deploy.AssetDirectory, "/home/devtech1/nico/vm/assets/") ||
		!strings.HasSuffix(deploy.StackPath, "/examples/nico-local/vm.yaml") || len(deploy.AssetSHA256) != 64 ||
		!strings.HasSuffix(deploy.AssetDirectory, "/"+deploy.AssetSHA256) {
		t.Fatalf("unexpected deploy result: %#v", deploy)
	}
	destroy, err := client.Destroy(DestroyRequest{WorkingDirectory: "/home/devtech1/nico/vm"})
	if err != nil {
		t.Fatal(err)
	}
	if !destroy.StackRemoved || !destroy.NetworksDetached || !destroy.MultusRemoved {
		t.Fatalf("unexpected destroy result: %#v", destroy)
	}
	uninstall, err := client.Uninstall(UninstallRequest{WorkingDirectory: "/home/devtech1/nico/vm", RuntimeUserID: 1001})
	if err != nil {
		t.Fatal(err)
	}
	if !uninstall.PackagesRemoved || !uninstall.WorkspaceRemoved {
		t.Fatalf("unexpected uninstall result: %#v", uninstall)
	}
}
