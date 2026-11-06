// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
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

func TestQEMUUserPackageSelection(t *testing.T) {
	for _, tc := range []struct {
		name, available, want, failure string
	}{
		{"older-ubuntu", "qemu-user-static", "qemu-user-static", ""},
		{"ubuntu-26", "qemu-user qemu-user-binfmt", "qemu-user qemu-user-binfmt", ""},
		{"missing-binfmt", "qemu-user", "", "qemu-user-binfmt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Model apt metadata availability, including apt-cache's success with
			// no package stanza for an unavailable package.
			script := `set -euo pipefail
apt-cache() {
  for candidate in ${AVAILABLE_PACKAGES}; do
    if [ "$2" = "$candidate" ]; then
      printf 'Package: %s\n' "$candidate"
    fi
  done
}
` + qemuUserPackagesRemoteScript + `printf '%s\n' "$qemu_user_packages"`
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "AVAILABLE_PACKAGES="+tc.available)
			output, err := cmd.CombinedOutput()
			if tc.failure != "" {
				if err == nil || !strings.Contains(string(output), "unavailable: "+tc.failure) {
					t.Fatalf("expected missing-package failure; got %v: %s", err, output)
				}
				return
			}
			if err != nil || strings.TrimSpace(string(output)) != tc.want {
				t.Fatalf("package selection = %q, %v; want %q", output, err, tc.want)
			}
		})
	}
}

func TestUninstallRetainsSharedHostPackages(t *testing.T) {
	installed := make(map[string]bool, len(runtimePackages))
	for _, packageName := range runtimePackages {
		installed[packageName] = true
	}
	uninstalled := make(map[string]bool)
	for _, packageName := range uninstallPackages() {
		uninstalled[packageName] = true
	}
	for packageName := range retainedRuntimePackages {
		if !installed[packageName] {
			t.Errorf("retained package %s is not installed by the task", packageName)
		}
		if uninstalled[packageName] {
			t.Errorf("shared host package %s would be removed", packageName)
		}
	}
	for _, packageName := range []string{"packer", "qemu-system-x86", "qemu-system-arm", "golang-go"} {
		if !uninstalled[packageName] {
			t.Errorf("task-owned package %s is missing from uninstall", packageName)
		}
	}
}

func TestPackageOwnershipMarkerSurvivesWorkspaceRemoval(t *testing.T) {
	workingDirectory := "/home/devtech1/nico/vm"
	marker := packageOwnershipMarker(workingDirectory)
	if marker != "/home/devtech1/nico/.vm.dante-installed-packages" {
		t.Fatalf("packageOwnershipMarker() = %q", marker)
	}
	if strings.HasPrefix(marker, workingDirectory+"/") {
		t.Fatalf("package ownership marker would be removed with the VM workspace: %s", marker)
	}
	kvmMarker := kvmGroupOwnershipMarker(workingDirectory)
	if kvmMarker != "/home/devtech1/nico/.vm.dante-kvm-group-added" {
		t.Fatalf("kvmGroupOwnershipMarker() = %q", kvmMarker)
	}
	if strings.HasPrefix(kvmMarker, workingDirectory+"/") {
		t.Fatalf("KVM group ownership marker would be removed with the VM workspace: %s", kvmMarker)
	}
}

func TestValidateWorkingDirectory(t *testing.T) {
	for _, valid := range []string{"/home/devtech1/nico-vm", "/opt/dante/nico-vm", "/var/lib/dante-nico-vm"} {
		got, err := validateWorkingDirectory(valid)
		if err != nil || got != valid {
			t.Fatalf("validateWorkingDirectory(%q) = %q, %v", valid, got, err)
		}
	}
	for _, invalid := range []string{
		"", ".", "relative/path", "/", "/home", "/home/devtech1", "/opt/nico\nvm",
		"/etc/dante/nico-vm", "/usr/local/dante-nico-vm", "/run/dante/nico-vm",
	} {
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

func TestBundledVMBinaryPathMatchesTargetArchitecture(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("DANTE_NICO_VM_TOOLS_DIR", directory)
	for machine, want := range map[string]string{
		"amd64":   filepath.Join(directory, "linux-amd64", "vm"),
		"x86_64":  filepath.Join(directory, "linux-amd64", "vm"),
		"arm64":   filepath.Join(directory, "linux-arm64", "vm"),
		"aarch64": filepath.Join(directory, "linux-arm64", "vm"),
	} {
		architecture, err := normalizeLinuxArchitecture(machine)
		if err != nil {
			t.Errorf("normalizeLinuxArchitecture(%q): %v", machine, err)
			continue
		}
		if got := bundledVMBinaryPathForArchitecture(architecture); got != want {
			t.Errorf("bundledVMBinaryPathForArchitecture(%q) = %q, want %q", architecture, got, want)
		}
	}
	if _, err := normalizeLinuxArchitecture("riscv64"); err == nil {
		t.Fatal("normalizeLinuxArchitecture(riscv64) unexpectedly succeeded")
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
		"examples/nico-local/run.sh":                                false,
		"examples/nico-local/down.sh":                               false,
		"examples/nico-local/stop-dpu-builds.sh":                    false,
		"examples/nico-local/stop-power-controller.sh":              false,
		"examples/nico-local/verify.sh":                             false,
		"examples/nico-local/recreate-hosts.sh":                     false,
		"examples/nico-local/verify-power-control.sh":               false,
		"examples/nico-local/vm.yaml":                               false,
		"examples/nico-local/arm64-services.Dockerfile":             false,
		"examples/nico-local/build-arm64-nico.sh":                   false,
		"examples/nico-local/bmc-mock/source.env":                   false,
		"examples/nico-local/build-bmc-mock.sh":                     false,
		"examples/nico-local/build-pxe-artifacts.sh":                false,
		"examples/nico-local/boot-artifacts/patch-scout-pxe-url.sh": false,
		"examples/nico-local/publish-site-root.sh":                  false,
		"examples/nico-local/boot-artifacts/arm64.ipxe":             false,
		"examples/nico-local/boot-artifacts/dhcp.network":           false,
		"examples/nico-local/cmd/nico-local-tftpd/main.go":          false,
		"examples/nico-local/bmc/Image.pkr.hcl":                     false,
		"examples/nico-local/bmc/first-boot.sh":                     false,
		"examples/nico-local/bmc/run-bmc.sh":                        false,
		"examples/nico-local/bmc/vm-nico-bmc.service":               false,
		"examples/nico-local/bmc-mock/Containerfile":                false,
		"examples/nico-local/bmc-mock/hpe-warm-reset.patch":         false,
		"examples/nico-local/bmc-mock/adapter/Cargo.toml":           false,
		"examples/nico-local/bmc-mock/adapter/Cargo.lock.patch":     false,
		"examples/nico-local/bmc-mock/adapter/src/main.rs":          false,
		"examples/nico-local/bmc-mock/adapter/src/media.rs":         false,
		"examples/nico-local/bmc-mock/adapter/src/redfish.rs":       false,
		"examples/nico-local/node/Image.pkr.hcl":                    false,
		"examples/nico-local/node-arm64/Image.pkr.hcl":              false,
		"examples/nico-local/dpu/Image.pkr.hcl":                     false,
		"examples/nico-local/dpu/machine-interface-id.sh":           false,
		"examples/nico-local/dpu/run-scout.sh":                      false,
		"examples/nico-local/dpu/vm-nico-dpu-agent.service":         false,
		"examples/nico-local/dpu/vm-nico-dpu-agent-scout.conf":      false,
		"examples/nico-local/dpu/vm-nico-dpu-scout.service":         false,
		"examples/nico-local/dpu/vm-nico-dhcp-server.service":       false,
		"examples/nico-local/dpu/vm-nico-metadata.service":          false,
		"examples/nico-local/dpu/run-metadata-relay.py":             false,
		"examples/nico-local/dpu/prepare-interfaces.sh":             false,
		"examples/nico-local/dpu/vm-nico-agent-filesystem.conf":     false,
		"examples/nico-local/k8s/networks.yaml":                     false,
		"examples/nico-local/k8s/router.yaml":                       false,
		"examples/nico-local/router/Dockerfile":                     false,
		"examples/nico-local/build-router.sh":                       false,
		"examples/nico-local/k8s/dhcp-relay.yaml":                   false,
		"examples/nico-local/k8s/pxe-patch.json":                    false,
		"examples/nico-e2e/images/dpu-agent/Dockerfile":             false,
		"examples/nico-e2e/images/dhcp-server/Dockerfile":           false,
		"examples/nico-local/build-pxe-builder.sh":                  false,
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
		if name == "examples/nico-local/run.sh" || name == "examples/nico-local/down.sh" ||
			name == "examples/nico-local/build-bmc-mock.sh" ||
			name == "examples/nico-local/stop-dpu-builds.sh" ||
			name == "examples/nico-local/stop-power-controller.sh" || name == "examples/nico-local/verify.sh" ||
			name == "examples/nico-local/verify-power-control.sh" ||
			name == "examples/nico-local/unexport-networks.sh" ||
			name == "examples/nico-local/attach-nico.sh" ||
			name == "examples/nico-local/publish-site-root.sh" ||
			name == "examples/nico-local/detach-nico.sh" || name == "examples/nico-local/vm.yaml" ||
			name == "examples/nico-local/k8s/dhcp-relay.yaml" ||
			name == "examples/nico-local/k8s/pxe-patch.json" ||
			name == "examples/nico-local/bmc/Image.pkr.hcl" || name == "examples/nico-local/bmc/first-boot.sh" ||
			name == "examples/nico-local/node/Image.pkr.hcl" || name == "examples/nico-local/node-arm64/Image.pkr.hcl" ||
			name == "examples/nico-local/dpu-target/Image.pkr.hcl" ||
			name == "examples/nico-local/bmc/run-bmc.sh" || name == "examples/nico-local/bmc/vm-nico-bmc.service" ||
			name == "examples/nico-local/bmc-mock/adapter/src/main.rs" ||
			name == "examples/nico-local/bmc-mock/adapter/src/media.rs" ||
			name == "examples/nico-local/bmc-mock/adapter/src/redfish.rs" ||
			name == "examples/nico-local/bmc-mock/Containerfile" ||
			name == "examples/nico-local/dpu/Image.pkr.hcl" || name == "examples/nico-local/dpu/machine-interface-id.sh" || name == "examples/nico-local/dpu/run-scout.sh" ||
			name == "examples/nico-local/dpu/vm-nico-dpu-agent.service" ||
			name == "examples/nico-local/dpu/vm-nico-metadata.service" ||
			name == "examples/nico-local/dpu/run-metadata-relay.py" ||
			name == "examples/nico-local/dpu/vm-nico-dpu-agent-scout.conf" ||
			name == "examples/nico-local/dpu/vm-nico-dpu-scout.service" ||
			name == "examples/nico-local/dpu/vm-nico-agent-filesystem.conf" ||
			name == "examples/nico-local/build-pxe-artifacts.sh" || name == "examples/nico-local/build-pxe-builder.sh" || name == "examples/nico-local/boot-artifacts/arm64.ipxe" ||
			name == "examples/nico-local/boot-artifacts/dhcp.network" ||
			name == "examples/nico-local/build-arm64-nico.sh" || name == "examples/nico-local/pxe-boot-dpus.sh" ||
			name == "examples/nico-local/pxe-boot-hosts.sh" ||
			name == "examples/nico-local/refresh-dpu-shim.sh" ||
			name == "examples/nico-local/k8s/router.yaml" ||
			name == "examples/nico-local/router/Dockerfile" ||
			name == "examples/nico-local/build-router.sh" {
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
	for _, requiredContract := range []string{
		`grep -q "stack machine configuration changed"`,
		`VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/unexport-networks.sh"`,
		"stack down --force --remove-orphans",
		"Recreating the DANTE-owned NICo VM stack",
		`stack down --force -f "$DEFERRED_VM_MANIFEST"`,
		`[ "$deployment_complete" != true ]`,
		`machine detach-config-drive "$machine"`,
		`start "$machine"`,
	} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset is missing changed-stack recovery contract %q", requiredContract)
		}
	}
	bootstrapStack := `stack up --force -f "$initial_vm_manifest"`
	attachNICo := `KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/attach-nico.sh"`
	publishSiteRoot := `KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/publish-site-root.sh"`
	completeStack := `stack up --force -f "$VM_MANIFEST"`
	bootstrapIndex := strings.Index(contents["examples/nico-local/run.sh"], bootstrapStack)
	attachIndex := strings.Index(contents["examples/nico-local/run.sh"], attachNICo)
	publishIndex := strings.Index(contents["examples/nico-local/run.sh"], publishSiteRoot)
	completeIndex := strings.LastIndex(contents["examples/nico-local/run.sh"], completeStack)
	if bootstrapIndex < 0 || attachIndex < 0 || publishIndex < 0 || completeIndex < 0 || bootstrapIndex > attachIndex || attachIndex > publishIndex || publishIndex > completeIndex {
		t.Error("deploy asset must attach NICo and publish its active site root after the bootstrap stack and before starting forced DPUs")
	}
	for _, requiredContract := range []string{
		`get secret "$source_secret" -n "$source_namespace"`,
		`index .data "tls.crt"`,
		`deployment/$pxe_deployment`,
		`/forge-boot-artifacts/blobs/internal/site-root.pem`,
		`mv -f -- "$temporary" "$destination"`,
	} {
		if !strings.Contains(contents["examples/nico-local/publish-site-root.sh"], requiredContract) {
			t.Errorf("site-root publisher is missing active NICo trust contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/run.sh"], "go.mod") {
		t.Error("deploy asset guesses source validity from a language manifest")
	}
	if strings.Contains(contents["examples/nico-local/run.sh"], "registry_has_architecture") {
		t.Error("deploy asset reuses fixed registry tags instead of rebuilding source-derived images")
	}
	for _, requiredContract := range []string{"PKR_VAR_nico_dpu_serial_log", "DPU Packer guest serial log (last 400 lines)", `tail -n 400 "$dpu_serial_log"`} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset is missing DPU Packer diagnostic contract %q", requiredContract)
		}
	}
	cleanupAsset := contents["examples/nico-local/stop-dpu-builds.sh"]
	for _, requiredContract := range []string{`process_cwd=${process_cwd% (deleted)}`, `"$assets_root/"*/examples/nico-local/dpu`, `"packer build -force Image.pkr.hcl "`, `qemu-system-aarch64 -serial file:$phase_dir/packer-dpu-serial.log`, `kill -TERM "$process_id"`, `kill -KILL "$process_id"`} {
		if !strings.Contains(cleanupAsset, requiredContract) {
			t.Errorf("shared DPU build cleanup asset is missing ownership contract %q", requiredContract)
		}
	}
	deployCleanup := `"$example_dir/stop-dpu-builds.sh"`
	armBuild := `"$example_dir/build-arm64-nico.sh" "$infra_source"`
	if cleanupIndex, buildIndex := strings.Index(contents["examples/nico-local/run.sh"], deployCleanup), strings.Index(contents["examples/nico-local/run.sh"], armBuild); cleanupIndex < 0 || buildIndex < 0 || cleanupIndex > buildIndex {
		t.Error("deploy asset does not stop prior workspace-owned DPU builds before starting expensive image work")
	}
	for _, requiredContract := range []string{"configure-vm-cache.py", "materialize_cached_dpu_pxe_input", "image export --flatten nico-local/dpu-os", "materialize-disk.py", "build -t nico-local/dpu-os"} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset is missing verified VM image cache contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/run.sh"], "--no-cache") {
		t.Error("deploy bypasses the complete vmctl input cache")
	}
	if strings.Contains(contents["examples/nico-local/run.sh"], "packer-manifest.json") {
		t.Error("deploy asset still depends on the retired Packer manifest sidecar")
	}
	imageMetadata := map[string][]string{
		"bmc/Image.pkr.hcl": {
			`vm_format     = "qcow2"`, `vm_arch       = var.nico_bmc_arch`, `vm_cpus       = "1"`,
			`vm_memory_mib = "1024"`, `vm_ssh_user   = "vm"`, "/run/vm-nico-bmc-ready",
		},
		"node/Image.pkr.hcl": {
			`vm_format     = "qcow2"`, `vm_arch       = "x86_64"`, `vm_cpus       = "1"`,
			`vm_memory_mib = "1024"`, `vm_ssh_user   = "vm"`, "/run/vm-nico-local-node-ready",
		},
		"dpu/Image.pkr.hcl": {
			`vm_format     = "qcow2"`, `vm_arch       = "aarch64"`, `vm_cpus       = "4"`,
			`vm_memory_mib = "4096"`, `vm_ssh_user   = "vm"`, "/run/vm-behavioral-dpu-ready",
		},
		"dpu-target/Image.pkr.hcl": {
			`vm_format     = "qcow2"`, `vm_arch       = "aarch64"`, `vm_cpus       = "4"`,
			`vm_memory_mib = "8192"`, `vm_boot_once  = "network"`, `vm_ssh_user   = "vm"`,
			"/run/vm-behavioral-dpu-ready",
		},
		"node-arm64/Image.pkr.hcl": {
			`vm_format     = "qcow2"`, `vm_arch       = "aarch64"`, `vm_cpus       = "4"`,
			`vm_memory_mib = "16384"`, `vm_ssh_user   = "vm"`, "/run/vm-nico-local-node-ready",
		},
	}
	for image, requiredContracts := range imageMetadata {
		content := contents["examples/nico-local/"+image]
		if strings.Contains(content, `post-processor "manifest"`) || strings.Contains(content, `"vm.`) {
			t.Errorf("%s still uses the retired Packer manifest metadata format", image)
		}
		for _, requiredContract := range requiredContracts {
			if !strings.Contains(content, requiredContract) {
				t.Errorf("%s is missing vm recipe metadata %q", image, requiredContract)
			}
		}
	}
	if !strings.Contains(contents["examples/nico-local/run.sh"], `"$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$VM_MANIFEST"`) {
		t.Error("stack images must resolve their current vmctl input keys")
	}
	pxeBuild := contents["examples/nico-local/build-pxe-artifacts.sh"]
	if strings.Contains(pxeBuild, "nico-local-disk-imaging.service") {
		t.Error("PXE builder must reuse the upstream imaging service, not start a second disk writer")
	}
	if _, exists := contents["examples/nico-local/boot-artifacts/nico-local-disk-imaging.service"]; exists {
		t.Error("archive must not include a duplicate disk imaging service")
	}
	for _, contract := range []string{
		`for artifact in scout.efi scout.squashfs carbide.efi carbide.root qcow-imager.efi; do`,
		`install -m 0644 "$artifact_input_dir/qcow-imager.efi" \
  "$context_dir/aarch64/qcow-imager.efi"`,
		`install -m 0644 "$work_dir/qcow-output/qcow-imager.efi" \
  "$context_dir/aarch64/nico-local-dpu-imager.efi"`,
	} {
		if !strings.Contains(pxeBuild, contract) {
			t.Errorf("PXE builder must keep tenant and DPU installers separate: missing %q", contract)
		}
	}
	for _, asset := range []string{"examples/nico-local/verify.sh", "examples/nico-local/k8s/pxe-patch.json"} {
		for _, artifact := range []string{"qcow-imager.efi", "nico-local-dpu-imager.efi"} {
			if !strings.Contains(contents[asset], artifact) {
				t.Errorf("%s must verify installer %s", asset, artifact)
			}
		}
	}
	for _, requiredContract := range []string{
		`docker cp "$artifact_container:/aarch64/$artifact" "$artifact_input_dir/$artifact"`,
		`$artifact_input_dir/scout.efi`,
		`$artifact_input_dir/scout.squashfs`,
		`$artifact_input_dir/carbide.efi`,
		`$artifact_input_dir/carbide.root`,
		`EMBED="$example_dir/boot-artifacts/arm64.ipxe"`,
	} {
		if !strings.Contains(pxeBuild, requiredContract) {
			t.Errorf("PXE artifact builder is missing native Scout artifact %q", requiredContract)
		}
	}
	if strings.Contains(pxeBuild, `"$work_dir/qcow-output/qcow-imager.efi" \
  "$context_dir/aarch64/scout.efi"`) {
		t.Error("PXE artifact builder still publishes the qcow imager as Scout")
	}
	for _, buildScript := range []string{"build-bmc-mock.sh", "build-dhcp-server.sh", "build-dpu-agent.sh", "build-router.sh"} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], buildScript) {
			t.Errorf("deploy asset does not invoke %s", buildScript)
		}
	}
	// The router image is consumed by k8s/router.yaml and by every DPU
	// shim's nico-evpn container; it must be built and pushed by the deploy,
	// not by hand, and must carry iptables for tenant egress NAT.
	for _, requiredContract := range []string{
		`--tag "$router_image" "$example_dir/router"`,
		"localhost:5000/nico/nico-local-router:nico-local",
		`--platform "linux/$service_arch" --push`,
		`service_arch=${NICO_SERVICE_ARCH:-arm64}`,
	} {
		if !strings.Contains(contents["examples/nico-local/build-router.sh"], requiredContract) {
			t.Errorf("router image build is missing contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/router/Dockerfile"], " nftables ") {
		t.Error("router image does not install nftables (tenant egress NAT)")
	}
	// Tenant internet egress: kernel default in the services VRF (advertised
	// by FRR only while it exists, via import-check), prefix-scoped
	// masquerade out the pod interface in a named nft table with counters, an
	// explicit return-path rule ahead of the l3mdev rule, MSS clamp for the
	// 1450-byte VXLAN path, and relay-bound traffic (DNS and the NICo API
	// proxy Scout needs during cleanup) sourced from the router so replies
	// can return. The prefix is rendered by attach-nico.sh from the shared
	// nico.TenantSitePrefix, never hardcoded here.
	for _, requiredContract := range []string{
		"      network 0.0.0.0/0\n",
		"tenant_site_prefix=DANTE_TENANT_SITE_PREFIX",
		`ip route replace table 10050100 default via "$pod_gateway" dev eth0 onlink metric 100`,
		`ip rule add to "$tenant_site_prefix" lookup 10050100 priority 900`,
		"table ip nico_egress {",
		"type nat hook postrouting priority srcnat; policy accept;",
		`oifname "eth0" ip saddr $tenant_site_prefix counter masquerade`,
		`oifname "bmcadmin" ip saddr $tenant_site_prefix ip daddr { 192.168.49.1, 192.168.50.1 } udp dport 53 counter masquerade`,
		`oifname "bmcadmin" ip saddr $tenant_site_prefix ip daddr 192.168.49.1 tcp dport { 53, 443, 5000 } counter masquerade`,
		"sysctl -w net.bridge.bridge-nf-call-iptables=0",
		// Mutable tag rebuilt by build-router.sh: a cached stale image has no
		// nftables and crash-loops the pod.
		"imagePullPolicy: Always",
		// Container restarts reuse the netns: EVPN links must be recreated.
		`for link in svi50100 vxlan-evpn br-evpn; do`,
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/router.yaml"], requiredContract) {
			t.Errorf("router is missing tenant egress contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/k8s/router.yaml"], "7.243.100.0") {
		t.Error("router must not hardcode the tenant prefix; attach-nico.sh renders it from nico.TenantSitePrefix")
	}
	// Evaluating "rt mtu" on bridged frames crashed the station kernel; no
	// route-dependent nft expressions may run in this pod's forward path.
	if strings.Contains(contents["examples/nico-local/k8s/router.yaml"], "maxseg size set rt mtu") {
		t.Error("router must not clamp MSS via rt mtu (kernel NULL dereference on bridged TCP)")
	}
	// The relay masquerade is port-scoped to its listeners; an all-port rule
	// would turn the relay into a general tenant boundary.
	if strings.Contains(contents["examples/nico-local/k8s/router.yaml"], "ip daddr 192.168.49.1 counter masquerade") {
		t.Error("router must scope the relay masquerade to the relay's listener ports")
	}
	// PXE stays un-NATed: NICo matches boot requests by remote IP.
	if strings.Contains(contents["examples/nico-local/k8s/router.yaml"], "daddr 192.168.49.202") {
		t.Error("router must not masquerade tenant traffic towards the PXE server")
	}
	for _, requiredContract := range []string{
		"TENANT_SITE_PREFIX=${NICO_LOCAL_TENANT_SITE_PREFIX:-" + nico.TenantSitePrefix + "}",
		`sed -e "s|DANTE_TENANT_SITE_PREFIX|$TENANT_SITE_PREFIX|g" "$example_dir/k8s/router.yaml" | kube apply -f -`,
	} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("Multus attachment is missing tenant prefix rendering contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		"192.168.49.1:5000/nico/forge-dpu-agent",
		"192.168.49.1:5000/nico/forge-dhcp-server",
	} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset is missing relayed DPU image reference %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		`http://${next-server}:8080/api/v0/pxe/boot`,
		"nico-retry-provisioning",
	} {
		if !strings.Contains(contents["examples/nico-local/boot-artifacts/arm64.ipxe"], requiredContract) {
			t.Errorf("ARM64 iPXE profile is missing NICo boot contract %q", requiredContract)
		}
	}
	for _, requiredArtifact := range []string{"scout.efi", "scout.squashfs", "carbide.efi", "carbide.root"} {
		if !strings.Contains(contents["examples/nico-local/k8s/pxe-patch.json"], requiredArtifact) {
			t.Errorf("PXE deployment does not verify required ARM64 artifact %q", requiredArtifact)
		}
	}
	for _, requiredContract := range []string{
		`cp /nico-local-site-root/ca.crt /forge-boot-artifacts/blobs/internal/site-root.pem`,
		`"secretName": "nico-pxe-certificate"`,
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/pxe-patch.json"], requiredContract) {
			t.Errorf("PXE deployment is missing durable site-root contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], `location = \"192.168.49.1:5000\"`) {
		t.Error("DPU Packer asset does not trust the relayed registry endpoint")
	}
	if !strings.Contains(contents["examples/nico-local/node-arm64/Image.pkr.hcl"], `vm_memory_mib = "16384"`) {
		t.Error("ARM64 PXE host does not reserve enough memory to unpack Scout")
	}
	for recipe, architecture := range map[string]string{"node": "x86_64", "node-arm64": "aarch64", "dpu": "aarch64", "dpu-target": "aarch64"} {
		if !strings.Contains(contents["examples/nico-local/"+recipe+"/Image.pkr.hcl"], `vm_arch       = "`+architecture+`"`) {
			t.Errorf("%s recipe is missing vmctl architecture metadata", recipe)
		}
	}
	for _, requiredContract := range []string{
		"ubuntu-24.04-server-cloudimg-arm64.img",
		`qemu_binary          = "qemu-system-aarch64"`,
		`disk_interface       = "virtio-scsi"`,
		`source      = "../node/first-boot.sh"`,
		`vm_arch       = "aarch64"`,
		`vm_ssh_user   = "vm"`,
		`WantedBy=cloud-init.target`,
		`sudo systemctl enable vm-first-boot.service`,
	} {
		if !strings.Contains(contents["examples/nico-local/node-arm64/Image.pkr.hcl"], requiredContract) {
			t.Errorf("ARM64 PXE host is missing bootable disk contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		`/api/v0/cloud-init/dpu/user-data`,
		`nico_machine_interface_id_from_user_data`,
		`interface-id = "$DPU_MACHINE_INTERFACE_ID"`,
		`DPU_MACHINE_INTERFACE_ID=%s`,
	} {
		if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], requiredContract) {
			t.Errorf("DPU Packer asset is missing machine-interface identity contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], "UseRoutes=no\n\n      [Route]\n      Destination=$DPU_ADMIN_CIDR\n      Gateway=_dhcp4\n      EOF\n          systemctl restart systemd-networkd") {
		t.Error("DPU admin network must route management services through its DHCP gateway before discovery")
	}
	for _, requiredContract := range []string{
		`--machine-interface-id=\([0-9A-Fa-f]`,
		`NICo cloud-init data did not contain a machine interface ID`,
		`NICo cloud-init data contained conflicting machine interface IDs`,
	} {
		if !strings.Contains(contents["examples/nico-local/dpu/machine-interface-id.sh"], requiredContract) {
			t.Errorf("DPU machine-interface parser is missing contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/build-arm64-nico.sh"], "complete=true") ||
		strings.Contains(contents["examples/nico-local/build-arm64-nico.sh"], "docker image inspect") {
		t.Error("ARM64 build asset trusts fixed-name outputs without rebuilding source")
	}
	if !strings.Contains(contents["examples/nico-local/build-arm64-nico.sh"], "NICO_LOCAL_CARGO_HOME") ||
		strings.Contains(contents["examples/nico-local/build-arm64-nico.sh"], "$HOME/.cargo") {
		t.Error("ARM64 build asset must isolate its Cargo cache from the remote user's home")
	}
	for _, requiredContract := range []string{"build-arm64-nico.sh", "NICO_BMC_VIRSH_BINARY", "NICO_HARDWARE_SHIM_BINARY", "NICO_FLINT_BINARY", "nico_bmc_virsh_binary", "nico_hardware_shim_binary", "nico_flint_binary"} {
		if !strings.Contains(contents["examples/nico-local/run.sh"], requiredContract) {
			t.Errorf("deploy asset does not build required ARM DPU input %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"--state-file /var/lib/vm-bmc-mock/accounts.json", "--state-backend libvirt", "--libvirt-domain power-target", "--virsh-path /usr/local/libexec/vm-bmc-virsh", "vm-bmc-virsh-media:/var/lib/vm-bmc-virsh:rw", "detach-disk power-target", "--dpu-bmc-firmware", "--dpu-uefi-firmware", "--dpu-cec-firmware", "--dpu-nic-firmware", "seccomp=unconfined"} {
		if !strings.Contains(contents["examples/nico-local/bmc/run-bmc.sh"], requiredContract) {
			t.Errorf("BMC runner is missing vmctl simulator contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"BF-25.10-24", "4.13.2-12-g943a91640d", "00.02.0195.0000_n02", "32.47.3576", "nico_bmc_virsh_binary", "/etc/vm/nico-local-defaults", "BMC_HARDWARE_PROFILE='dell_poweredge_r750'"} {
		if !strings.Contains(contents["examples/nico-local/bmc/Image.pkr.hcl"], requiredContract) {
			t.Errorf("BMC image is missing firmware/power contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"patch --forward --batch --fuzz=0", "hpe-warm-reset.patch", "adapter/Cargo.lock.patch", "crates/vm-bmc-mock", "tar --exclude=.git", `"$patched_source"`, `--file "$adapter_inputs/Containerfile"`} {
		if !strings.Contains(contents["examples/nico-local/build-bmc-mock.sh"], requiredContract) {
			t.Errorf("BMC builder is missing isolated adapter build contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/build-bmc-mock.sh"], "vmctl-bmc-runtime.patch") {
		t.Error("BMC builder still applies the retired runtime patch")
	}
	// The VM Redfish contract (media identity, one-time media boot) lives in
	// the adapter; restarts load the persistent definition through upstream's flag.
	for _, requiredContract := range []string{"restart_loads_persistent_definition"} {
		if !strings.Contains(contents["examples/nico-local/bmc-mock/adapter/src/main.rs"], requiredContract) {
			t.Errorf("vm-bmc-mock adapter is missing contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"VM.BootOnce", "MediaId"} {
		if !strings.Contains(contents["examples/nico-local/bmc-mock/adapter/src/redfish.rs"], requiredContract) {
			t.Errorf("vm-bmc-mock adapter is missing Redfish contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"cargo build --locked --release --package vm-bmc-mock", `ENTRYPOINT ["/usr/local/bin/vm-bmc-mock"]`} {
		if !strings.Contains(contents["examples/nico-local/bmc-mock/Containerfile"], requiredContract) {
			t.Errorf("BMC Containerfile is missing contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/run.sh"], "nico_forge_root_ca") ||
		strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], "nico_forge_root_ca") {
		t.Error("NICo-local DPU image still embeds a build-time control-plane CA")
	}
	for _, retiredContract := range []string{"microk8s enable multus", "microk8s enable community", "multus-installed", "multus-community-installed"} {
		if strings.Contains(contents["examples/nico-local/run.sh"], retiredContract) || strings.Contains(contents["examples/nico-local/down.sh"], retiredContract) {
			t.Errorf("NICo VM lifecycle still owns generic MicroK8s Multus setup %q", retiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/down.sh"], "stack down --force --remove-orphans") {
		t.Error("destroy asset does not remove all resources owned by older revisions of the NICo VM stack")
	}
	for _, requiredContract := range []string{`host_interface=$(printf '%s' "$result"`, `if [ -n "$host_interface" ]; then`, `network unexport "$network"`} {
		if !strings.Contains(contents["examples/nico-local/unexport-networks.sh"], requiredContract) {
			t.Errorf("network cleanup asset is missing idempotent unexport contract %q", requiredContract)
		}
	}
	destroyCleanup := `"$example_dir/stop-dpu-builds.sh"`
	if cleanupIndex, stackDownIndex := strings.Index(contents["examples/nico-local/down.sh"], destroyCleanup), strings.Index(contents["examples/nico-local/down.sh"], "stack down --force --remove-orphans"); cleanupIndex < 0 || stackDownIndex < 0 || cleanupIndex > stackDownIndex {
		t.Error("destroy asset does not stop workspace-owned DPU builds before tearing down the VM stack")
	}
	if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], "snapshot_resource") ||
		!strings.Contains(contents["examples/nico-local/detach-nico.sh"], "restore_resource") {
		t.Error("Multus attachment assets do not capture and restore NICo state")
	}
	for _, requiredContract := range []string{
		`set_top_level_bool("allow_insecure_discovery"; true)`,
		`disable_site_explorer_machine_creation`,
		`create_machines = false`,
		`[networks.admin]`,
		`type = \"admin\"`,
		`prefix = \"192.168.49.0/24\"`,
		`gateway = \"192.168.49.1\"`,
		`[networks.nico-local-bmc-underlay]`,
		`prefix = \"192.168.50.0/24\"`,
		`gateway = \"192.168.50.1\"`,
		`reserve_first = 5`,
		`[site_explorer]`,
		`override_target_port = 8443`,
	} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("Multus attachment does not reconcile test-only NICo site config %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/attach-nico.sh"], "[networks.nico-local-admin-underlay]") {
		t.Error("Multus attachment creates a second admin segment instead of reconciling networks.admin")
	}
	if !strings.Contains(contents["examples/nico-local/verify-power-control.sh"], "https://127.0.0.1:8443/redfish/v1/") {
		t.Error("BMC power verification does not use the same Redfish port as NICo Site Explorer")
	}
	for _, requiredContract := range []string{"--detach --replace", "podman wait", `</dev/tcp/127.0.0.1/"$1"`, "touch \"$ready_file\""} {
		if !strings.Contains(contents["examples/nico-local/bmc/run-bmc.sh"], requiredContract) {
			t.Errorf("BMC runner does not enforce self-healing readiness contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"ExecStartPre=-/usr/bin/podman rm -f nico-bmc", "ExecStop=-/usr/bin/podman stop -t 10 nico-bmc", "ExecStopPost=-/usr/bin/podman rm -f nico-bmc", "TimeoutStopSec=30"} {
		if !strings.Contains(contents["examples/nico-local/bmc/vm-nico-bmc.service"], requiredContract) {
			t.Errorf("BMC service does not enforce self-healing container lifecycle contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"egress_interface", "expected exactly one BMC egress interface", "route-metric: 100", "route-metric: 500"} {
		if !strings.Contains(contents["examples/nico-local/bmc/first-boot.sh"], requiredContract) {
			t.Errorf("BMC first boot does not configure isolated NICo and registry egress routes: missing %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		"nico-vault-token",
		"IFS= read -r VAULT_TOKEN",
		"machines/all_hosts/factory_default/bmc-metadata-items/$HOST_BMC_VENDOR",
		"machines/all_dpus/factory_default/bmc-metadata-items/root",
		"machines/bmc/site/root",
		"machines/all_hosts/site_default/uefi-metadata-items/auth",
		"machines/all_dpus/site_default/uefi-metadata-items/auth",
		`mac_address=$(printf '02:00:00:%02x:00:01' "$number")`,
		`snapshot_vault_path "machines/bmc/$mac_address/root" "dpu-bmc-$number-root"`,
		"snapshot_vault_path",
	} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("Multus attachment does not reconcile Site Explorer credential contract %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/attach-nico.sh"], "/opt/carbide/nico-admin-cli credential add-bmc") {
		t.Error("Multus attachment must not invoke the admin CLI with nico-api's non-admin workload certificate")
	}
	// A router pod that outlives an unexport-networks.sh bridge deletion keeps
	// orphaned host-side veths, severing every DPU from the 10.120.0.1 VTEP:
	// the router must be restarted with the other Multus-attached deployments,
	// gated on rollout completion, and verified to hold both attachments.
	for _, requiredContract := range []string{
		"kube rollout restart deployment/nico-local-router -n nico-system",
		"nico-pxe nico-dhcp nico-bmc-proxy nico-api nico-local-dhcp-relay nico-local-router",
		`router_pod=$(ready_pod nico-local-router)`,
		`select(.interface == "fabric" or .interface == "bmcadmin")] | length == 2`,
	} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("Multus attachment is missing router lifecycle contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		"deployment/nico-local-router configmap/nico-local-router",
		"deployment/nico-local-bmc-time",
	} {
		if !strings.Contains(contents["examples/nico-local/detach-nico.sh"], requiredContract) {
			t.Errorf("NICo detachment does not clean up DANTE-owned resource %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/attach-nico.sh"], `put_vault_username_password "machines/bmc/$mac_address/root"`) {
		t.Error("Multus attachment must not bypass the NICo API for per-MAC BMC credential updates")
	}
	for _, requiredContract := range []string{
		"restore_vault_path",
		`restore_vault_path "machines/bmc/$mac_address/root" "dpu-bmc-$number-root"`,
		"vault kv metadata delete",
		"preserving $SNAPSHOT_DIR for retry",
	} {
		if !strings.Contains(contents["examples/nico-local/detach-nico.sh"], requiredContract) {
			t.Errorf("Multus detach does not restore Site Explorer credential contract %q", requiredContract)
		}
	}
	for _, retiredPrecondition := range []string{
		"NICo site config is missing the 192.168.49.0/24 admin underlay",
		"NICo site config is missing the 192.168.50.0/24 BMC underlay",
		"NICo site config must enable insecure discovery",
	} {
		if strings.Contains(contents["examples/nico-local/attach-nico.sh"], retiredPrecondition) {
			t.Errorf("Multus attachment still requires externally prepared NICo site config %q", retiredPrecondition)
		}
	}
	for _, asset := range []string{"attach-nico.sh", "detach-nico.sh", "verify.sh"} {
		if !strings.Contains(contents["examples/nico-local/"+asset], "KUBE_FEATURE_WatchListClient=false") {
			t.Errorf("%s does not disable the incompatible kubectl watch-list client", asset)
		}
	}
	for _, requiredContract := range []string{"networks.admin", "192.168.49.0/24", "192.168.50.0/24", "VM discovery network", "8443", "create_machines_disabled"} {
		if !strings.Contains(contents["examples/nico-local/verify.sh"], requiredContract) {
			t.Errorf("VM verification does not enforce NICo discovery network contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"nico-local-$role-bmc-$number", "/run/vm-nico-bmc-ready", "vm-nico-bmc.service", "timed out waiting for NICo BMC Redfish readiness"} {
		if !strings.Contains(contents["examples/nico-local/verify.sh"], requiredContract) {
			t.Errorf("VM verification does not gate machine flow on live BMC Redfish endpoints: missing %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{`"$number" -le "$FORCE_INJECT"`, "/opt/forge/machine_cert.pem", "timed out waiting for directly injected DPU-agent registration"} {
		if !strings.Contains(contents["examples/nico-local/verify.sh"], requiredContract) {
			t.Errorf("VM verification does not gate the lifecycle partition on direct DPU-agent registration: missing %q", requiredContract)
		}
	}
	if strings.Contains(contents["examples/nico-local/attach-nico.sh"], "already has a different CARBIDE_STATIC_PXE_URL") ||
		!strings.Contains(contents["examples/nico-local/attach-nico.sh"], ".data.CARBIDE_STATIC_PXE_URL = $url") {
		t.Error("Multus attachment must apply its PXE URL after snapshotting prior NICo state")
	}
	if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], "apply --server-side --field-manager=dante-nico-vm") {
		t.Error("Multus network definitions must tolerate restored client-side apply metadata")
	}
	if !strings.Contains(contents["examples/nico-local/k8s/dhcp-relay.yaml"], "add: [NET_BIND_SERVICE, NET_RAW]") {
		t.Error("DHCP relay does not have the minimal capabilities needed to bind UDP/67 and use raw sockets")
	}
	for _, requiredContract := range []string{
		"DPU_CLIENT_MACS = {\n      bytes.fromhex(f\"020000{number:02x}0003\")\n      for number in range(1, MACHINE_COUNT + 1)\n    }",
		"ADMIN_CLIENT_MACS = HOST_CLIENT_MACS | INJECTED_DPU_CLIENT_MACS\n",
		"command: [sysctl, -w, net.ipv4.ip_forward=1]",
		"PXE_BOOT_CLIENT_MACS = HOST_CLIENT_MACS | BLANK_DPU_CLIENT_MACS",
		"client_mac in PXE_BOOT_CLIENT_MACS",
		`PXE_HTTP_BOOT_URL = b"http://192.168.49.202:8080/public/blobs/internal/aarch64/ipxe.efi"`,
		`SERVER = (os.environ["NICO_DHCP_SERVICE_HOST"], 67)`,
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/dhcp-relay.yaml"], requiredContract) {
			t.Errorf("DHCP relay is missing host PXE bootstrap contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		`REGISTRY_LISTEN = ("192.168.49.1", 5000)`,
		`REGISTRY_UPSTREAM = (os.environ["NICO_LOCAL_REGISTRY_UPSTREAM_IP"], 5000)`,
		"def proxy_stream",
		"fieldPath: status.hostIP",
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/dhcp-relay.yaml"], requiredContract) {
			t.Errorf("DHCP relay is missing registry proxy contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		`DNS_LISTEN = (("192.168.49.1", 53), ("192.168.50.1", 53))`,
		`DNS_UPSTREAM = (os.environ["NICO_DNS_SERVICE_HOST"], 53)`,
		`API_UPSTREAM = ("192.168.49.176", 1079)`,
		"def proxy_dns",
		`"carbide-api.forge": ADMIN_LINK_SELECTION`,
		`"carbide-static-pxe.forge": PXE_SERVER`,
		"for code in (5, 6)",
		"message = append_option(message, code, link_selection)",
		// nico-dns is site-authoritative only (NXDOMAIN for the internet); the
		// relay falls back to the pod's own cluster resolver for those so DPUs
		// and tenants resolve public names through 192.168.49.1.
		`DNS_FALLBACK = (fields[1], 53)`,
		"def dns_needs_fallback(response):",
		"(response[3] & 0x0F) in (2, 3, 5)",
		"response = resolve_dns_tcp(header, packet, DNS_FALLBACK)",
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/dhcp-relay.yaml"], requiredContract) {
			t.Errorf("DHCP relay is missing DNS proxy contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		`"name": "nico-local-pxe-port-80"`,
		`"name": "PXE_BIND_PORT"`,
		`"value": "80"`,
		`--arg pxe_image "$pxe_image"`,
		`select(.name == "nico-local-pxe-port-80")`,
	} {
		if !strings.Contains(contents["examples/nico-local/k8s/pxe-patch.json"]+contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("PXE deployment is missing port 80 compatibility contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		"Core must be initially deployed with networks.admin=192.168.49.0/24",
		"prepare-nico-lab-config.lab_admin_cidr",
		"prepare-nico-lab-config.lab_oob_cidr",
		`."nico-provisioning-server-ipv4" = "192.168.49.202"`,
		`."carbide-provisioning-server-ipv4" = "192.168.49.202"`,
	} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("NICo attachment is missing bootstrap network guard %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{
		"http://192.168.49.1:5000/v2/",
		"network_ready_count=$FORCE_INJECT",
		`"$number" -le "$network_ready_count"`,
		"timed out waiting for NICo admin DHCP and registry relay readiness",
	} {
		if !strings.Contains(contents["examples/nico-local/verify.sh"], requiredContract) {
			t.Errorf("VM verification is missing relay readiness contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], "has no Ready pod after rollout") {
		t.Error("Multus attachment does not report an actionable error when a deployment loses readiness after rollout")
	}
	for _, requiredContract := range []string{`readinessProbe:{`, `tcpSocket:{port:"grpc"}`, `kube patch deployment nico-api`} {
		if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], requiredContract) {
			t.Errorf("Multus attachment does not gate nico-api on its gRPC listener: missing %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/verify.sh"], `.readinessProbe.tcpSocket.port == "grpc"`) {
		t.Error("VM verification does not enforce nico-api gRPC readiness")
	}
	if !strings.Contains(contents["examples/nico-local/attach-nico.sh"], "rollout restart deployment/nico-local-dhcp-relay") {
		t.Error("Multus attachment does not recreate a DHCP relay pod whose sandbox predates Multus readiness")
	}
	for _, requiredContract := range []string{"releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-arm64.img", `iso_checksum = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"`, `disk_interface       = "virtio-scsi"`, `cdrom_interface      = "virtio-scsi"`, `net_device           = "virtio-net"`, `cd_label             = "CIDATA"`, "nico_dpu_serial_log", "qemu-system-aarch64", "var.nico_local_arm_accelerator", `var.nico_local_arm_accelerator == "kvm" ? "host" : "max"`, "nico_hardware_shim_binary", "nico_flint_binary", "forge_scout_binary", "/opt/forge/forge-scout", "vm-nico-dpu-scout.service", "sudo podman system reset --force", "/opt/forge/config.toml", "DPU_FABRIC_PEER_IPS", `vm_arch       = "aarch64"`} {
		if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], requiredContract) {
			t.Errorf("DPU Packer asset is missing ARM boundary contract %q", requiredContract)
		}
	}
	dpuImage := contents["examples/nico-local/dpu/Image.pkr.hcl"]
	for _, requiredContract := range []string{
		`/public/blobs/internal/site-root.pem`,
		`openssl x509 -in "$site_root_tmp" -noout`,
		`openssl verify -CAfile "$site_root_tmp" "$site_root_tmp"`,
		`mv -f -- "$site_root_tmp" /opt/forge/forge_root.pem`,
		`--cacert /opt/forge/forge_root.pem "$NICO_CORE_API"`,
	} {
		if !strings.Contains(dpuImage, requiredContract) {
			t.Errorf("DPU Packer asset is missing runtime site-root trust contract %q", requiredContract)
		}
	}
	rootInstallIndex := strings.Index(dpuImage, `mv -f -- "$site_root_tmp" /opt/forge/forge_root.pem`)
	agentStartIndex := strings.Index(dpuImage, "systemctl enable --now vm-nico-dpu-scout.service vm-nico-dhcp-server.service vm-nico-dpu-agent.service")
	if rootInstallIndex < 0 || agentStartIndex < 0 || rootInstallIndex > agentStartIndex {
		t.Error("DPU first boot must install the PXE-published site root before starting NICo services")
	}
	for _, aptContract := range []string{"Acquire::Languages=none", "Acquire::Retries=5", "Acquire::http::Timeout=120", "Acquire::IndexTargets::deb::DEP-11::DefaultEnabled=false", "Acquire::IndexTargets::deb::CNF::DefaultEnabled=false"} {
		if !strings.Contains(contents["examples/nico-local/dpu/Image.pkr.hcl"], aptContract) {
			t.Errorf("DPU Packer asset is missing apt reliability contract %q", aptContract)
		}
	}
	for _, asset := range []string{"bmc/Image.pkr.hcl", "node/Image.pkr.hcl"} {
		if !strings.Contains(contents["examples/nico-local/"+asset], "var.nico_local_x86_accelerator") {
			t.Errorf("%s does not select KVM or TCG from the managed-host architecture", asset)
		}
		for _, imageContract := range []string{
			"releases/noble/release-20260814/ubuntu-24.04-server-cloudimg-",
			`iso_checksum         = "file:https://cloud-images.ubuntu.com/releases/noble/release-20260814/SHA256SUMS"`,
		} {
			if !strings.Contains(contents["examples/nico-local/"+asset], imageContract) {
				t.Errorf("%s does not pin the validated x86 base image contract %q", asset, imageContract)
			}
		}
	}
	for _, requiredContract := range []string{`"$example_dir/cmd/nico-local-tftpd/main.go"`, "boot-artifacts/dhcp.network", "docker.io/library/debian:trixie-slim", "nico-local-$builder_arch-trixie-v1", "--tools-tree=", `sh "$example_dir/build-pxe-builder.sh"`, "artifact_base_image=${NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE:-}", "NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE is required", `GOARCH="$builder_arch"`, `--platform "linux/$builder_arch"`} {
		if !strings.Contains(contents["examples/nico-local/build-pxe-artifacts.sh"], requiredContract) {
			t.Errorf("PXE artifact builder is missing contract %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"docker.io/library/debian:trixie-slim", "openssl", "systemd-ukify", "docker commit", "dante_vm_cache_pull nico-vm-pxe-builder"} {
		if !strings.Contains(contents["examples/nico-local/build-pxe-builder.sh"], requiredContract) {
			t.Errorf("standalone PXE compiler is missing prerequisite %q", requiredContract)
		}
	}
	for _, architectureContract := range []string{
		"aarch64|arm64)\n    builder_arch=arm64",
		"x86_64|amd64)\n    builder_arch=amd64",
	} {
		if !strings.Contains(contents["examples/nico-local/build-pxe-artifacts.sh"], architectureContract) {
			t.Errorf("PXE artifact builder is missing architecture mapping %q", architectureContract)
		}
	}
	for _, retiredContract := range []string{"GOARCH=amd64", "--platform linux/amd64 --push"} {
		if strings.Contains(contents["examples/nico-local/build-pxe-artifacts.sh"], retiredContract) {
			t.Errorf("PXE artifact builder retains fixed amd64 contract %q", retiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/boot-artifacts/dhcp.network"], "DHCP=yes") {
		t.Error("PXE imaging environment does not configure DHCP")
	}
	if strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent.service"], "nico-hardware-shim.service") {
		t.Error("native DPU startup must let NICo launch the HBN pod without a host-service dependency cycle")
	}
	if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent.service"], "--enable-metadata-service") {
		t.Error("the real DPU agent metadata service must be enabled")
	}
	if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent.service"], "Wants=kubelet@mgmt.service vm-nico-metadata.service") {
		t.Error("starting the DPU agent must also start its tenant metadata transport")
	}
	for _, contract := range []string{`[metadata-service]`, `address = "127.0.0.1:7777"`, `source      = "vm-nico-metadata.service"`, `/etc/systemd/system/vm-nico-metadata.service`} {
		if !strings.Contains(dpuImage, contract) {
			t.Errorf("DPU image is missing metadata contract %q", contract)
		}
	}
	for _, contract := range []string{"/usr/local/libexec/nico-metadata-relay", "PartOf=vm-nico-dpu-agent.service"} {
		if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-metadata.service"], contract) {
			t.Errorf("metadata transport is missing contract %q", contract)
		}
	}
	for _, contract := range []string{"bind=169.254.169.254", "pf0dpu1", "so-bindtodevice={name}", "TCP4:127.0.0.1:7777"} {
		if !strings.Contains(contents["examples/nico-local/dpu/run-metadata-relay.py"], contract) {
			t.Errorf("metadata relay is missing contract %q", contract)
		}
	}
	for _, requiredContract := range []string{"Requires=vm-nico-dpu-scout.service", "After=vm-nico-dpu-scout.service"} {
		if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent-scout.conf"], requiredContract) {
			t.Errorf("DPU agent Scout ordering is missing %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"Before=vm-nico-dhcp-server.service vm-nico-dpu-agent.service", "ExecStart=/usr/local/libexec/run-nico-dpu-scout", "RemainAfterExit=yes"} {
		if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-scout.service"], requiredContract) {
			t.Errorf("DPU Scout service is missing %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"/public/blobs/internal/site-root.pem", "--machine-interface-id=\"$DPU_MACHINE_INTERFACE_ID\"", "auto-detect", "NICo DPU Scout discovery completed"} {
		if !strings.Contains(contents["examples/nico-local/dpu/run-scout.sh"], requiredContract) {
			t.Errorf("DPU Scout runner is missing %q", requiredContract)
		}
	}
	for _, requiredContract := range []string{"ExecStart=/opt/forge/forge-dpu-agent", "--agent-platform-type=dpu-os", "kubelet@mgmt.service"} {
		if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent.service"], requiredContract) {
			t.Errorf("DPU agent service is missing native runtime contract %q", requiredContract)
		}
	}
	for _, retiredContract := range []string{"NO_DPU_CONTAINERS", "--agent-platform-type=containerized"} {
		if strings.Contains(contents["examples/nico-local/dpu/vm-nico-dpu-agent.service"], retiredContract) {
			t.Errorf("DPU agent service retains unsupported extension runtime %q", retiredContract)
		}
	}
	for _, requiredContract := range []string{"d /dev/mst 0755 root root -", "f /dev/mst/mt41692_pciconf0 0600 root root -"} {
		if !strings.Contains(contents["examples/nico-local/dpu/vm-nico-agent-filesystem.conf"], requiredContract) {
			t.Errorf("DPU agent filesystem is missing fake MST device contract %q", requiredContract)
		}
	}
	for _, retiredContract := range []string{"nico-dpu-bootstrap", "nico-host-discovery", "nico-redfish-overlay", "nico_dpu_bootstrap", "nico_scout_binary"} {
		for name, content := range contents {
			if strings.Contains(content, retiredContract) {
				t.Errorf("embedded asset %s retains retired shim contract %q", name, retiredContract)
			}
		}
	}
	if !strings.Contains(contents["examples/nico-local/pxe-boot-dpus.sh"], `guest_arch`) ||
		!strings.Contains(contents["examples/nico-local/refresh-dpu-shim.sh"], `guest_arch`) {
		t.Error("DPU maintenance assets do not reject stale non-ARM guests")
	}
	for _, requiredContract := range []string{
		`bmc="nico-local-dpu-bmc-$number"`,
		`"ResetType":"ForceRestart"`,
		`/redfish/v1/Systems/Bluefield/Actions/ComputerSystem.Reset`,
	} {
		if !strings.Contains(contents["examples/nico-local/pxe-boot-dpus.sh"], requiredContract) {
			t.Errorf("PXE DPU rearm asset is missing Redfish power-control contract %q", requiredContract)
		}
	}
	if !strings.Contains(contents["examples/nico-local/down.sh"], "no DANTE NICo attachment snapshot exists") {
		t.Error("destroy asset does not preserve Kubernetes state when no DANTE snapshot exists")
	}
	if !strings.Contains(contents["examples/nico-local/verify.sh"], "systemctl --user is-active --quiet vm-daemon.service") {
		t.Error("verify asset does not require the native vm user daemon")
	}
	if strings.Contains(contents["examples/nico-local/vm.yaml"], "\n      DPU_FABRIC_PEER_IP:\n") {
		t.Error("VM stack still includes the obsolete singular fabric peer setting")
	}
	for _, requiredContract := range []string{"restore_failed=0", "restored deployment did not become healthy", `exit "$restore_failed"`} {
		if !strings.Contains(contents["examples/nico-local/detach-nico.sh"], requiredContract) {
			t.Errorf("Multus detach asset does not preserve cleanup after an unhealthy restored rollout: missing %q", requiredContract)
		}
	}
	var stack struct {
		Networks map[string]any `yaml:"networks"`
		VMs      map[string]struct {
			PowerTarget string `yaml:"power_target"`
			Arch        string `yaml:"arch"`
			SMBIOS      struct {
				Manufacturer string `yaml:"manufacturer"`
				Product      string `yaml:"product"`
				Serial       string `yaml:"serial"`
			} `yaml:"smbios"`
		} `yaml:"vms"`
	}
	if err := yaml.Unmarshal([]byte(contents["examples/nico-local/vm.yaml"]), &stack); err != nil {
		t.Fatal(err)
	}
	if len(stack.Networks) != 5 || len(stack.VMs) != 12 {
		t.Fatalf("embedded stack has %d networks and %d VMs, want 5 and 12", len(stack.Networks), len(stack.VMs))
	}
	for bmc, target := range map[string]string{
		"nico-local-host-bmc-1": "nico-local-host-1", "nico-local-dpu-bmc-1": "nico-local-dpu-1",
		"nico-local-host-bmc-2": "nico-local-host-2", "nico-local-dpu-bmc-2": "nico-local-dpu-2",
		"nico-local-host-bmc-3": "nico-local-host-3", "nico-local-dpu-bmc-3": "nico-local-dpu-3",
	} {
		if got := stack.VMs[bmc].PowerTarget; got != target {
			t.Errorf("%s power_target = %q, want %q", bmc, got, target)
		}
	}
	for _, vm := range []string{
		"nico-local-host-1", "nico-local-host-bmc-1", "nico-local-dpu-bmc-1",
		"nico-local-host-2", "nico-local-host-bmc-2", "nico-local-dpu-bmc-2",
		"nico-local-host-3", "nico-local-host-bmc-3", "nico-local-dpu-bmc-3",
	} {
		if got := stack.VMs[vm].Arch; got != "x86_64" {
			t.Errorf("%s arch = %q, want x86_64", vm, got)
		}
	}
	for index, dpu := range []string{"nico-local-dpu-1", "nico-local-dpu-2", "nico-local-dpu-3"} {
		if got := stack.VMs[dpu].Arch; got != "aarch64" {
			t.Errorf("%s arch = %q, want aarch64", dpu, got)
		}
		if got := stack.VMs[dpu].SMBIOS.Manufacturer; got != "Nvidia" {
			t.Errorf("%s SMBIOS manufacturer = %q, want Nvidia", dpu, got)
		}
		if got := stack.VMs[dpu].SMBIOS.Product; got != "BlueField-3 DPU" {
			t.Errorf("%s SMBIOS product = %q, want BlueField-3 DPU", dpu, got)
		}
		wantSerial := fmt.Sprintf("MT0200000%d0003", index+1)
		if got := stack.VMs[dpu].SMBIOS.Serial; got != wantSerial {
			t.Errorf("%s SMBIOS serial = %q, want %q", dpu, got, wantSerial)
		}
	}
}

func TestBundledDPUSimulationArchiveIsDeterministic(t *testing.T) {
	directory := t.TempDir()
	artifacts := map[string]struct {
		content string
		mode    os.FileMode
	}{
		"linux-amd64/vm-bmc-virsh":           {content: "amd64-bmc-virsh", mode: 0o755},
		"linux-arm64/nico-hardware-shim":     {content: "arm64-shim", mode: 0o755},
		"linux-arm64/nico-flint":             {content: "arm64-flint", mode: 0o755},
		"systemd/nico-hardware-shim.service": {content: "[Service]\n", mode: 0o644},
	}
	for name, artifact := range artifacts {
		filename := filepath.Join(directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(artifact.content), artifact.mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DANTE_NICO_VM_TOOLS_DIR", directory)
	archive, digest, err := bundledDPUSimulationArchive()
	if err != nil {
		t.Fatal(err)
	}
	secondArchive, secondDigest, err := bundledDPUSimulationArchive()
	if err != nil {
		t.Fatal(err)
	}
	if len(digest) != 64 || digest != secondDigest || !bytes.Equal(archive, secondArchive) {
		t.Fatalf("bundled tool archive is not deterministic: %q %q", digest, secondDigest)
	}
	gzipReader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	defer gzipReader.Close()
	found := make(map[string]bool, len(artifacts))
	tarReader := tar.NewReader(gzipReader)
	for {
		header, nextErr := tarReader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		artifact, ok := artifacts[header.Name]
		if !ok {
			t.Fatalf("unexpected bundled tool archive member: %s", header.Name)
		}
		if header.Mode != int64(artifact.mode.Perm()) {
			t.Errorf("%s mode = %#o, want %#o", header.Name, header.Mode, artifact.mode.Perm())
		}
		content, err := io.ReadAll(tarReader)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != artifact.content {
			t.Errorf("%s content = %q, want %q", header.Name, content, artifact.content)
		}
		found[header.Name] = true
	}
	for name := range artifacts {
		if !found[name] {
			t.Errorf("bundled tool archive is missing %s", name)
		}
	}
}

func TestDeployRemoteScriptChecksConsumedPrerequisites(t *testing.T) {
	script := deployRemoteScript("/home/devtech1/nico/vm/assets/digest", "/home/devtech1/src/infra-controller", "/home/devtech1/nico/vm")
	for _, forbidden := range []string{"infra_source}/go.mod", "NICO_HARDWARE_SHIM_SOURCE", "just --justfile", "Cargo.toml"} {
		if strings.Contains(script, forbidden) {
			t.Errorf("deploy preflight contains speculative source check %q", forbidden)
		}
	}
	for _, required := range []string{"command in curl docker go jq make packer patch tar", "docker buildx version", "/proc/sys/fs/binfmt_misc/${required_binfmt}", "for build_platform in linux/amd64 linux/arm64", `docker buildx build --platform "${build_platform}" --no-cache --progress=plain --output type=cacheonly -`, "RUN /bin/true", "rerun install-nico-vm-prereqs to activate cross-architecture binfmt support", "127.0.0.1:5000/v2/", "PKR_VAR_nico_local_x86_accelerator=kvm", "PKR_VAR_nico_local_x86_accelerator=tcg", "PKR_VAR_nico_local_arm_accelerator=kvm", "PKR_VAR_nico_local_arm_accelerator=tcg", "vm-daemon.service", `"${vm_binary}" --state-dir "${state_directory}" ps`, `"${VM_BIN}" doctor`, "get nodes --no-headers", "examples/nico-local/run.sh"} {
		if !strings.Contains(script, required) {
			t.Errorf("deploy preflight is missing prerequisite %q", required)
		}
	}
	if strings.Contains(script, `"${vm_binary}" setup`) || strings.Contains(script, `loginctl enable-linger "${runtime_user}"`) {
		t.Error("deploy must consume the daemon installed by install-nico-vm-prereqs without restarting it")
	}
}

func TestCrossArchitectureBinfmtRemoteScript(t *testing.T) {
	installScript := crossArchitectureBinfmtRemoteScript(true)
	deployScript := crossArchitectureBinfmtRemoteScript(false)
	for _, required := range []string{
		"x86_64|amd64) required_binfmt=qemu-aarch64",
		"aarch64|arm64) required_binfmt=qemu-x86_64",
		"/proc/sys/fs/binfmt_misc/${required_binfmt}",
		"grep -Fqx enabled",
		"grep -Eq '^flags:.*F'",
		`awk '$1 == "interpreter" { print $2 }'`,
		"rerun install-nico-vm-prereqs",
	} {
		if !strings.Contains(installScript, required) || !strings.Contains(deployScript, required) {
			t.Errorf("cross-architecture binfmt scripts are missing %q", required)
		}
	}
	if !strings.Contains(installScript, "sudo_cmd systemctl restart systemd-binfmt.service") {
		t.Fatal("install must refresh binfmt registrations after installing QEMU")
	}
	if strings.Contains(deployScript, "systemctl restart") {
		t.Fatal("deploy must validate host prerequisites without mutating system services")
	}
}

func TestDestroyRemoteScriptMakesWorkspaceRemovalOptional(t *testing.T) {
	script := destroyRemoteScript("/home/devtech1/nico/vm/assets/digest", "/home/devtech1/nico/vm", false)
	readyIndex := strings.Index(script, `"${vm_binary}" --state-dir "${state_directory}" ps`)
	downIndex := strings.Index(script, `"${asset_root}/examples/nico-local/down.sh"`)
	daemonIndex := strings.LastIndex(script, `"${vm_binary}" setup --uninstall`)
	disableIndex := strings.Index(script, `loginctl disable-linger "${runtime_user}"`)
	removeIndex := strings.Index(script, `rm -rf -- "${working_directory}"`)
	if readyIndex < 0 || downIndex < readyIndex || daemonIndex < downIndex || disableIndex < daemonIndex || removeIndex < disableIndex {
		t.Fatalf("destroy script does not order daemon readiness, lifecycle, and workspace cleanup safely:\n%s", script)
	}
	for _, required := range []string{`remove_vm_dir=false`, `if [ "${remove_vm_dir}" = true ]`} {
		if !strings.Contains(script, required) {
			t.Errorf("destroy script is missing optional workspace-removal contract %q", required)
		}
	}
	if strings.Contains(script, `setup_output="$("${vm_binary}" setup`) || strings.Contains(script, `loginctl enable-linger "${runtime_user}"`) {
		t.Fatal("destroy must use the running daemon without reinstalling it")
	}
	for _, required := range []string{"cleanup_failed=0", "vm user daemon is not ready; continuing task-owned cleanup", "NICo VM stack cleanup reported an error; continuing task-owned cleanup", `exit "${cleanup_failed}"`} {
		if !strings.Contains(script, required) {
			t.Errorf("destroy script does not retain task-owned cleanup after a lifecycle error: missing %q", required)
		}
	}
}

func TestPrepareDestroyRemoteScriptOnlyRemovesIncompleteWorkspace(t *testing.T) {
	script := prepareDestroyRemoteScript("/home/devtech1/nico/vm", false)
	for _, required := range []string{`"${state_directory}/state.db"`, `"${state_directory}/machines"`, "workspace-local vm binary is missing while VM state remains", `rm -rf -- "${working_directory}"`, "DANTE_NICO_VM_NOT_INSTALLED=true"} {
		if !strings.Contains(script, required) {
			t.Errorf("destroy preflight is missing %q", required)
		}
	}
	stateIndex := strings.Index(script, `if [ -e "${state_directory}/state.db" ]`)
	removeIndex := strings.Index(script, `rm -rf -- "${working_directory}"`)
	if stateIndex < 0 || removeIndex < stateIndex {
		t.Fatalf("destroy preflight does not guard workspace removal with a VM state check:\n%s", script)
	}
}

func TestInstallVMDaemonRemoteScriptUsesUnprivilegedUserUnit(t *testing.T) {
	preflight := validateVMDaemonSetupRemoteScript("/home/devtech1/nico/vm/bin/vm")
	if !strings.Contains(preflight, `"${vm_binary}" setup --help`) {
		t.Fatal("daemon capability preflight does not validate setup support")
	}
	script := installVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm")
	for _, required := range []string{`vm_binary='/home/devtech1/nico/vm/bin/vm'`, `"${vm_binary}" setup`, "User lingering: enabled ($(id -un))", "grep -Fqx", "systemctl --user is-active --quiet vm-daemon.service", "50-dante-kvm-affinity.conf", "vm-daemon-kvm-launcher", "ExecStart=", "NotifyAccess=all", "CPUAffinity=", "KillMode=process", `-machine virt,accel=kvm`, `-cpu host`, `run_with_refreshed_kvm_group`, `/usr/bin/sg`, `/usr/bin/setsid`, `candidate_arguments[1]`, `does not have effective kvm group`, `Cpus_allowed_list:`, `for (field_index = 2; field_index <= NF; field_index++)`} {
		if !strings.Contains(script, required) {
			t.Errorf("daemon install script is missing %q", required)
		}
	}
	if strings.Contains(script, "sudo") {
		t.Fatal("user daemon install must not use sudo")
	}
	if strings.Contains(script, "for (index =") {
		t.Fatal("daemon install script must not use awk's built-in index name as a loop variable")
	}
	readinessLoop := strings.Index(script, "for attempt in {1..50}; do")
	activeCheck := strings.Index(script, "if systemctl --user is-active --quiet vm-daemon.service; then")
	mainPIDCheck := strings.Index(script, `main_pid="$(systemctl --user show vm-daemon.service -p MainPID --value)"`)
	if readinessLoop < 0 || activeCheck < readinessLoop || mainPIDCheck < activeCheck {
		t.Fatalf("daemon service and MainPID readiness checks must be polled inside the bounded loop:\n%s", script)
	}
	if strings.Count(script, "systemctl --user is-active --quiet vm-daemon.service") != 1 {
		t.Fatal("daemon service readiness must not be checked outside the bounded loop")
	}
}

func TestConfigureARMVMDaemonKVMAffinitySelectsBestHomogeneousGroup(t *testing.T) {
	cpuRoot := t.TempDir()
	for _, cpu := range []struct {
		index    string
		midr     string
		capacity string
	}{
		{index: "0", midr: "0x00000000410fd871", capacity: "700"},
		{index: "1", midr: "0x00000000410fd871", capacity: "700"},
		{index: "2", midr: "0x00000000410fd851", capacity: "1000"},
		{index: "3", midr: "0x00000000410fd851", capacity: "1000"},
	} {
		directory := filepath.Join(cpuRoot, "cpu"+cpu.index, "regs", "identification")
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "midr_el1"), []byte(cpu.midr+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cpuRoot, "cpu"+cpu.index, "cpu_capacity"), []byte(cpu.capacity+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	commandDirectory := t.TempDir()
	probeLog := filepath.Join(t.TempDir(), "probes")
	commands := map[string]string{
		"setsid": `#!/usr/bin/env bash
exec "$@"
`,
		"uname": `#!/usr/bin/env bash
if [ "${1:-}" = -m ]; then printf 'aarch64\n'; else exec /usr/bin/uname "$@"; fi
`,
		"taskset": `#!/usr/bin/env bash
[ "${1:-}" = -c ] || exit 2
cpu_set="${2:-}"
shift 2
export DANTE_TEST_CPU_SET="${cpu_set}"
exec "$@"
`,
		"id": `#!/usr/bin/env bash
case "${1:-}" in
  -un) printf 'devtech1\n' ;;
  -gn) printf 'devtech1\n' ;;
  -nG) printf 'devtech1 kvm\n' ;;
  *) exec /usr/bin/id "$@" ;;
esac
`,
		"sg": `#!/usr/bin/env bash
[ "${2:-}" = -c ] || exit 2
[ -z "${DANTE_TEST_SG_LOG:-}" ] || printf '%s\n' "${1:-}" >> "${DANTE_TEST_SG_LOG}"
exec bash -c "${3:-}"
`,
		"timeout": `#!/usr/bin/env bash
shift 3
exec "$@"
`,
		"qemu-system-aarch64": `#!/usr/bin/env bash
printf '%s\n' "${DANTE_TEST_CPU_SET}" >> "${DANTE_TEST_PROBE_LOG}"
while IFS= read -r line; do :; done
`,
	}
	for name, content := range commands {
		if err := os.WriteFile(filepath.Join(commandDirectory, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	configHome := filepath.Join(t.TempDir(), "config")
	vmBinary := filepath.Join(t.TempDir(), "bin", "vm")
	if err := os.MkdirAll(filepath.Dir(vmBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vmBinary, []byte("#!/usr/bin/env bash\nprintf '%s\\n' \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sgLog := filepath.Join(t.TempDir(), "sg-groups")
	testHome := t.TempDir()
	procStatus := filepath.Join(t.TempDir(), "status")
	if err := os.WriteFile(procStatus, []byte("Cpus_allowed_list:\t2,3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runConfigure := func() []byte {
		t.Helper()
		// The Linux launcher deliberately uses an absolute setsid path. Route
		// that dependency to the existing test double on every test platform.
		script := remoteShellPrefix() + configureARMVMDaemonKVMRemoteScript(vmBinary, cpuRoot, filepath.Join(commandDirectory, "sg"))
		script = strings.ReplaceAll(script, "/usr/bin/setsid", filepath.Join(commandDirectory, "setsid"))
		script = strings.ReplaceAll(script, "/proc/self/status", procStatus)
		command := exec.Command("bash", "-c", script)
		command.Env = append(os.Environ(),
			"PATH="+commandDirectory+":"+os.Getenv("PATH"),
			"HOME="+testHome,
			"XDG_CONFIG_HOME="+configHome,
			"DANTE_TEST_PROBE_LOG="+probeLog,
			"DANTE_TEST_SG_LOG="+sgLog,
		)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("configure ARM KVM affinity: %v\n%s", err, output)
		}
		return output
	}
	output := runConfigure()
	dropinPath := filepath.Join(configHome, "systemd", "user", "vm-daemon.service.d", "50-dante-kvm-affinity.conf")
	dropin, err := os.ReadFile(dropinPath)
	if err != nil {
		t.Fatal(err)
	}
	launcherPath := filepath.Join(filepath.Dir(vmBinary), "vm-daemon-kvm-launcher")
	wantDropin := fmt.Sprintf("# Managed by DANTE install-nico-vm-prereqs.\n[Service]\nExecStart=\nExecStart=%q\nNotifyAccess=all\nCPUAffinity=2 3\nKillMode=process\n", launcherPath)
	if string(dropin) != wantDropin {
		t.Fatalf("affinity drop-in = %q, want %q", dropin, wantDropin)
	}
	launcher, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"Managed by DANTE install-nico-vm-prereqs for refreshed KVM group access", "runtime_primary_group", filepath.Join(commandDirectory, "setsid") + ` "${sg_binary}" kvm`, "forward_termination", vmBinary} {
		if !strings.Contains(string(launcher), required) {
			t.Errorf("KVM daemon launcher is missing %q:\n%s", required, launcher)
		}
	}
	launcherInfo, err := os.Stat(launcherPath)
	if err != nil {
		t.Fatal(err)
	}
	if launcherInfo.Mode().Perm() != 0o755 {
		t.Fatalf("KVM daemon launcher mode = %o, want 755", launcherInfo.Mode().Perm())
	}
	if err := os.WriteFile(probeLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runConfigure()
	secondDropin, err := os.ReadFile(dropinPath)
	if err != nil {
		t.Fatal(err)
	}
	secondLauncher, err := os.ReadFile(launcherPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(secondDropin, dropin) || !bytes.Equal(secondLauncher, launcher) {
		t.Fatal("repeated ARM KVM configuration changed the managed runtime files")
	}
	if err := os.WriteFile(sgLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	launcherCommand := exec.Command(launcherPath)
	launcherCommand.Env = append(os.Environ(),
		"PATH="+commandDirectory+":"+os.Getenv("PATH"),
		"DANTE_TEST_SG_LOG="+sgLog,
	)
	launcherOutput, err := launcherCommand.CombinedOutput()
	if err != nil {
		t.Fatalf("run KVM daemon launcher: %v\n%s", err, launcherOutput)
	}
	if string(launcherOutput) != "daemon\n" {
		t.Fatalf("KVM daemon launcher arguments = %q, want daemon", launcherOutput)
	}
	launcherGroups, err := os.ReadFile(sgLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(launcherGroups) != "kvm\ndevtech1\n" {
		t.Fatalf("KVM daemon launcher group transitions = %q, want kvm then primary group", launcherGroups)
	}
	probes, err := os.ReadFile(probeLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(probes) != "0\n1\n2\n3\n2,3\n" {
		t.Fatalf("KVM probe CPU sets = %q, want every core followed by the selected group", probes)
	}
	for _, expected := range []string{
		"ARM KVM core probe: CPU 0 ok", "ARM KVM core probe: CPU 3 ok",
		"VM daemon ARM KVM affinity:", "MIDR 0x00000000410fd851", "2 of 4 allowed cores",
	} {
		if !strings.Contains(string(output), expected) {
			t.Errorf("affinity output is missing %q:\n%s", expected, output)
		}
	}
}

func TestConfigureHostPolicyAppliesACLAfterUdevSettles(t *testing.T) {
	script := configureHostPolicyRemoteScript("/home/devtech1/nico/vm/bin/vm", 1000)
	if !strings.Contains(script, `/etc/udev/rules.d/99-dante-nico-vm-uaccess-${runtime_uid}.rules`) {
		t.Fatal("host policy ACL rule must run after the system uaccess rule")
	}
	if strings.Contains(script, `TAG+="uaccess"`) {
		t.Fatal("host policy must not delegate its persistent runtime-user ACL to logind")
	}
	triggerIndex := strings.Index(script, `udevadm trigger --action=change --settle`)
	settleIndex := strings.Index(script, `sudo_cmd udevadm settle`)
	aclIndex := strings.LastIndex(script, `sudo_cmd setfacl -m "u:${runtime_uid}:rw" "${device}"`)
	if triggerIndex < 0 || settleIndex < triggerIndex || aclIndex < settleIndex {
		t.Fatalf("host policy must apply the runtime-user ACL after the udev change event settles:\n%s", script)
	}
	for _, required := range []string{`.vm.dante-kvm-group-added`, `usermod -a -G kvm "${runtime_user}"`, `DANTE_NICO_VM_KVM_GROUP_USER`, `runtime_user_id must match the SSH user`} {
		if !strings.Contains(script, required) {
			t.Errorf("host policy is missing KVM group ownership behavior %q", required)
		}
	}
	if strings.Contains(script, "50-dante-kvm-affinity.conf") || strings.Contains(script, "vm-daemon-kvm-launcher") {
		t.Fatal("install host policy must not own daemon affinity cleanup")
	}
}

func TestRemoveDANTEKVMGroupAccessOnlyRemovesOwnedMembership(t *testing.T) {
	script := removeDANTEKVMGroupAccessRemoteScript("/home/devtech1/nico/vm")
	for _, required := range []string{`kvm_group_marker='/home/devtech1/nico/.vm.dante-kvm-group-added'`, `DANTE_NICO_VM_KVM_GROUP_USER=${runtime_user}:${runtime_uid}`, `sudo_cmd gpasswd -d "${runtime_user}" kvm`, `rm -f -- "${kvm_group_marker}"`} {
		if !strings.Contains(script, required) {
			t.Errorf("KVM group cleanup is missing %q", required)
		}
	}
	markerCheck := strings.Index(script, `DANTE_NICO_VM_KVM_GROUP_USER=${runtime_user}:${runtime_uid}`)
	removeIndex := strings.Index(script, `sudo_cmd gpasswd -d "${runtime_user}" kvm`)
	if markerCheck < 0 || removeIndex < markerCheck {
		t.Fatalf("KVM group cleanup does not validate ownership before membership removal:\n%s", script)
	}
}

func TestValidateVMDaemonReadyRemoteScriptUsesDaemonAPI(t *testing.T) {
	script := validateVMDaemonReadyRemoteScript("/home/devtech1/nico/vm/bin/vm", "/home/devtech1/nico/vm/state")
	for _, required := range []string{`systemctl --user is-active --quiet vm-daemon.service`, `state_directory='/home/devtech1/nico/vm/state'`, `"${vm_binary}" --state-dir "${state_directory}" ps`, "run install-nico-vm-prereqs first"} {
		if !strings.Contains(script, required) {
			t.Errorf("daemon readiness script is missing %q", required)
		}
	}
	if strings.Contains(script, `"${vm_binary}" setup`) {
		t.Fatal("daemon readiness validation must not reinstall or restart the daemon")
	}
}

func TestUserLingeringRemoteScriptsTrackDANTEOwnership(t *testing.T) {
	enable := enableUserLingeringRemoteScript("/home/devtech1/nico/vm")
	for _, required := range []string{"loginctl show-user", `loginctl enable-linger "${runtime_user}"`, "dante-user-linger-enabled", "DANTE_NICO_VM_LINGER_USER"} {
		if !strings.Contains(enable, required) {
			t.Errorf("lingering enable script is missing %q", required)
		}
	}
	disable := disableDANTEUserLingeringRemoteScript("/home/devtech1/nico/vm")
	for _, required := range []string{"dante-user-linger-enabled", "DANTE_NICO_VM_LINGER_USER", `loginctl disable-linger "${runtime_user}"`, "User lingering: disabled"} {
		if !strings.Contains(disable, required) {
			t.Errorf("lingering disable script is missing %q", required)
		}
	}
}

func TestUninstallVMDaemonRemoteScriptRequiresBinaryForInstalledUnit(t *testing.T) {
	script := uninstallVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm")
	for _, required := range []string{
		"XDG_CONFIG_HOME",
		"vm-daemon.service",
		`test -x "${vm_binary}"`,
		`"${vm_binary}" setup --uninstall`,
		"systemctl --user is-active --quiet vm-daemon.service",
		"50-dante-kvm-affinity.conf",
		"vm-daemon-kvm-launcher",
		"# Managed by DANTE install-nico-vm-prereqs.",
		`rm -f -- "${affinity_dropin}"`,
		`rm -f -- "${launcher_path}"`,
		`systemctl --user daemon-reload`,
	} {
		if !strings.Contains(script, required) {
			t.Errorf("daemon uninstall script is missing %q", required)
		}
	}
	if strings.Contains(script, "sudo") {
		t.Fatal("user daemon uninstall must not use sudo")
	}
	if strings.Contains(script, `rm -f -- "${daemon_unit}"`) {
		t.Fatal("DANTE must delegate managed base-unit validation and removal to vm setup --uninstall")
	}
}

func TestUninstallVMDaemonRemoteScriptRemovesManagedLegacyAffinityArtifacts(t *testing.T) {
	root := t.TempDir()
	configHome := filepath.Join(root, "config")
	unitDirectory := filepath.Join(configHome, "systemd", "user")
	dropinDirectory := filepath.Join(unitDirectory, "vm-daemon.service.d")
	binDirectory := filepath.Join(root, "bin")
	for _, directory := range []string{dropinDirectory, binDirectory} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	unit := filepath.Join(unitDirectory, "vm-daemon.service")
	dropin := filepath.Join(dropinDirectory, "50-dante-kvm-affinity.conf")
	qemuDropin := filepath.Join(dropinDirectory, "60-dante-vmaas-qemu.conf")
	nativeQEMUDropin := filepath.Join(dropinDirectory, nativeQEMUDropInName)
	calls := filepath.Join(root, "systemctl-calls")
	vmBinary := filepath.Join(binDirectory, "vm")
	launcher := filepath.Join(binDirectory, "vm-daemon-kvm-launcher")
	systemctl := filepath.Join(binDirectory, "systemctl")
	files := map[string]struct {
		contents string
		mode     os.FileMode
	}{
		unit:             {contents: "# Managed by vm setup.\n", mode: 0o644},
		dropin:           {contents: "# Managed by DANTE install-nico-vm-prereqs.\n[Service]\n", mode: 0o644},
		qemuDropin:       {contents: "# Managed by DANTE install-vmaas-host-qemu.\n[Service]\nEnvironment=VM_QEMU_SYSTEM_AARCH64=/opt/qemu/bin/qemu-system-aarch64\n", mode: 0o644},
		nativeQEMUDropin: {contents: "# Managed by DANTE install-nico-vm-prereqs for managed passt networking.\n[Service]\nEnvironment=VM_QEMU_SYSTEM_X86_64=/usr/local/lib/vm/qemu/current/bin/qemu-system-x86_64\n", mode: 0o644},
		launcher:         {contents: "#!/usr/bin/env bash\nexit 0\n", mode: 0o755},
		vmBinary:         {contents: "#!/usr/bin/env bash\nrm -f -- \"${XDG_CONFIG_HOME}/systemd/user/vm-daemon.service\"\n", mode: 0o755},
		systemctl:        {contents: "#!/usr/bin/env bash\necho \"$*\" >>" + shellQuote(calls) + "\ncase \"$*\" in *is-active*) exit 3 ;; esac\nexit 0\n", mode: 0o755},
	}
	for filename, file := range files {
		if err := os.WriteFile(filename, []byte(file.contents), file.mode); err != nil {
			t.Fatal(err)
		}
	}

	command := exec.Command("bash", "-euo", "pipefail", "-c", uninstallVMDaemonRemoteScript(vmBinary))
	command.Env = append(os.Environ(), "XDG_CONFIG_HOME="+configHome, "PATH="+binDirectory+":"+os.Getenv("PATH"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("legacy uninstall failed: %v\n%s", err, output)
	}
	for _, removed := range []string{unit, dropin, qemuDropin, nativeQEMUDropin, launcher, dropinDirectory} {
		if _, err := os.Lstat(removed); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("legacy uninstall left %s: %v", removed, err)
		}
	}
	recorded, err := os.ReadFile(calls)
	if err != nil || !strings.Contains(string(recorded), "--user daemon-reload\n") {
		t.Fatalf("uninstall must reload the user manager after removing drop-ins: %v\n%s", err, recorded)
	}
}

func TestVMDaemonRemoteScriptsAreValidBash(t *testing.T) {
	for name, script := range map[string]string{
		"validate-setup":     validateVMDaemonSetupRemoteScript("/home/devtech1/nico/vm/bin/vm"),
		"validate-ready":     validateVMDaemonReadyRemoteScript("/home/devtech1/nico/vm/bin/vm", "/home/devtech1/nico/vm/state"),
		"configure-policy":   configureHostPolicyRemoteScript("/home/devtech1/nico/vm/bin/vm", 1000),
		"configure-affinity": configureARMVMDaemonKVMRemoteScript("/home/devtech1/nico/vm/bin/vm", "/sys/devices/system/cpu", "/usr/bin/sg"),
		"remove-kvm-group":   "runtime_uid=1000\nsudo_cmd() { :; }\n" + removeDANTEKVMGroupAccessRemoteScript("/home/devtech1/nico/vm"),
		"enable-lingering":   enableUserLingeringRemoteScript("/home/devtech1/nico/vm"),
		"configure-binfmt":   crossArchitectureBinfmtRemoteScript(true),
		"install":            installVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm"),
		"uninstall":          uninstallVMDaemonRemoteScript("/home/devtech1/nico/vm/bin/vm"),
		"disable-lingering":  disableDANTEUserLingeringRemoteScript("/home/devtech1/nico/vm"),
		"deploy":             deployRemoteScript("/home/devtech1/nico/vm/assets/digest", "/home/devtech1/src/infra-controller", "/home/devtech1/nico/vm"),
		"prepare-destroy":    prepareDestroyRemoteScript("/home/devtech1/nico/vm", false),
		"destroy":            destroyRemoteScript("/home/devtech1/nico/vm/assets/digest", "/home/devtech1/nico/vm", false),
		"nested-preflight":   nestedVirtualizationPreflightScript,
	} {
		t.Run(name, func(t *testing.T) {
			command := exec.Command("bash", "-n")
			command.Stdin = strings.NewReader(remoteShellPrefix() + script)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("invalid bash: %v\n%s", err, output)
			}
		})
	}
}

func TestDeployRejectsRelativeRemotePaths(t *testing.T) {
	useDryRun(t)
	base := DeployRequest{
		WorkingDirectory:    "/home/devtech1/nico/vm",
		InfraControllerPath: "/home/devtech1/src/infra-controller",
		KubeconfigPath:      "/home/devtech1/.kube/config",
	}
	for name, mutate := range map[string]func(*DeployRequest){
		"infra controller": func(req *DeployRequest) { req.InfraControllerPath = "infra-controller" },
		"kubeconfig":       func(req *DeployRequest) { req.KubeconfigPath = ".kube/config" },
		"kubectl":          func(req *DeployRequest) { req.KubectlPath = "kubectl" },
	} {
		t.Run(name, func(t *testing.T) {
			req := base
			mutate(&req)
			if _, err := NewClient(nil).Deploy(req); err == nil || !strings.Contains(err.Error(), "absolute remote path") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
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
	if !result.Ready || !result.DaemonInstalled || result.VMBinaryPath != "/home/devtech1/nico/vm/bin/vm" || result.RuntimeUserID != 1001 ||
		result.VMBinarySource != "dante-bundled-binary" || result.VMBinarySHA256 != "dry-run" || result.VMVersion != "dry-run" {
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
		KubeconfigPath:      "/home/devtech1/.kube/config",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !deploy.MultusAttached || deploy.VMCount != 12 || deploy.MachineCount != 3 || deploy.ForceInjected != 0 ||
		!strings.HasPrefix(deploy.AssetDirectory, "/home/devtech1/nico/vm/assets/") ||
		deploy.StackPath != "/home/devtech1/nico/vm/state/dante-phases/vm.yaml" || len(deploy.AssetSHA256) != 64 ||
		!strings.HasSuffix(deploy.AssetDirectory, "/"+deploy.AssetSHA256) || len(deploy.ToolSHA256) != 64 ||
		!strings.HasSuffix(deploy.ToolDirectory, "/"+deploy.ToolSHA256) {
		t.Fatalf("unexpected deploy result: %#v", deploy)
	}
	if err := client.Verify(VerifyRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		KubeconfigPath:   "/home/devtech1/.kube/config",
	}); err != nil {
		t.Fatal(err)
	}
	destroy, err := client.Destroy(DestroyRequest{WorkingDirectory: "/home/devtech1/nico/vm"})
	if err != nil {
		t.Fatal(err)
	}
	if !destroy.StackRemoved || !destroy.NetworksDetached || !destroy.MultusRemoved || !destroy.DaemonRemoved || destroy.WorkspaceRemoved {
		t.Fatalf("unexpected destroy result: %#v", destroy)
	}
	uninstall, err := client.Uninstall(UninstallRequest{WorkingDirectory: "/home/devtech1/nico/vm", RuntimeUserID: 1001})
	if err != nil {
		t.Fatal(err)
	}
	if !uninstall.DaemonRemoved || !uninstall.PackagesRemoved || uninstall.WorkspaceRemoved {
		t.Fatalf("unexpected uninstall result: %#v", uninstall)
	}
	destroyWithRemoval, err := client.Destroy(DestroyRequest{WorkingDirectory: "/home/devtech1/nico/vm", RemoveVMDir: true})
	if err != nil || !destroyWithRemoval.WorkspaceRemoved {
		t.Fatalf("unexpected destroy-with-removal result: %#v, %v", destroyWithRemoval, err)
	}
	uninstallWithRemoval, err := client.Uninstall(UninstallRequest{WorkingDirectory: "/home/devtech1/nico/vm", RemoveVMDir: true, RuntimeUserID: 1001})
	if err != nil || !uninstallWithRemoval.WorkspaceRemoved {
		t.Fatalf("unexpected uninstall-with-removal result: %#v, %v", uninstallWithRemoval, err)
	}
}

func TestDeployDryRunScalesAndPartitionsManagedHosts(t *testing.T) {
	useDryRun(t)
	deploy, err := NewClient(nil).Deploy(DeployRequest{
		WorkingDirectory:    "/home/devtech1/nico/vm",
		InfraControllerPath: "/home/devtech1/nico/infra-controller",
		KubeconfigPath:      "/home/devtech1/.kube/config",
		Machines:            5,
		ForceInject:         2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if deploy.MachineCount != 5 || deploy.VMCount != 20 || deploy.ForceInjected != 2 || len(deploy.ManagedHosts) != 5 {
		t.Fatalf("unexpected scalable deploy result: %#v", deploy)
	}
	for index, host := range deploy.ManagedHosts {
		if host.ForceInjected != (index < 2) {
			t.Errorf("host %d force-injected = %t", index+1, host.ForceInjected)
		}
	}
}

func TestNativeHostSetupPreservesCompatibilityOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name         string
		supported    bool
		deviceBuilds bool
		status       int
	}{
		{"legacy", false, false, 0}, {"native", true, false, 0}, {"failed-native", true, false, 42},
		{"device-builds", true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			vm := filepath.Join(root, "vm")
			help := "exit 1"
			if tc.supported {
				help = "echo --native-devices"
			}
			if tc.deviceBuilds {
				help = "echo --native-devices --device-builds"
			}
			if err := os.WriteFile(vm, []byte("#!/bin/sh\n"+help+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			script := configureHostPolicyRemoteScript(vm, 1000)
			_, native, found := strings.Cut(script, "# New runtimes own native-device installation.")
			if !found {
				t.Fatal("missing native setup boundary")
			}
			prefix := fmt.Sprintf(`set -euo pipefail
vm_binary=%s
runtime_uid=1000
profile_path=/fixture/compatibility-profile
DOCKER_CONFIG=/fixture/docker-auth
sudo_cmd() {
  printf '%%s\n' "$*"
  if [ "$1" = env ]; then shift 2; fi
  if [ "$1" = "$vm_binary" ]; then return %d; fi
}
`, shellQuote(vm), tc.status)
			output, err := exec.Command("bash", "-c", prefix+"# New runtimes own native-device installation."+native).CombinedOutput()
			if (err != nil) != (tc.status != 0) {
				t.Fatalf("unexpected result: %v\n%s", err, output)
			}
			want := ""
			if tc.supported {
				options := "--apply --development --native-devices"
				if tc.deviceBuilds {
					options += " --device-builds"
				}
				want = "env DOCKER_CONFIG=/fixture/docker-auth " + vm + " --state-dir " + filepath.Join(filepath.Dir(root), "state") + " host setup " + options + " --skip-deps --user-id 1000\n"
				if tc.status == 0 {
					want += "apparmor_parser -R /fixture/compatibility-profile\nrm -- /fixture/compatibility-profile\n"
				}
			}
			if string(output) != want {
				t.Fatalf("calls = %q, want %q", output, want)
			}
		})
	}
}
