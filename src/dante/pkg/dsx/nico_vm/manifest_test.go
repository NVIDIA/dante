// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRenderStackManifestScalesAndPartitionsManagedHosts(t *testing.T) {
	exampleDirectory := "/home/devtech1/nico/vm/assets/test/examples/nico-local"
	content, err := renderStackManifest(5, 2, exampleDirectory, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Networks) != 7 {
		t.Fatalf("rendered %d networks, want M+2 = 7", len(manifest.Networks))
	}
	if len(manifest.VMs) != 20 {
		t.Fatalf("rendered %d VMs, want 4M = 20", len(manifest.VMs))
	}
	for imageName, buildDirectory := range map[string]string{
		"nico-local/node":       "node",
		"nico-local/bmc":        "bmc",
		"nico-local/dpu-target": "dpu-target",
	} {
		image, ok := manifest.Images[imageName].(map[string]any)
		if !ok {
			t.Fatalf("missing image %s", imageName)
		}
		want := exampleDirectory + "/" + buildDirectory
		if image["build"] != want {
			t.Errorf("%s build = %v, want %s", imageName, image["build"], want)
		}
	}
	for number := 1; number <= 5; number++ {
		name := "nico-local-dpu-" + strconv.Itoa(number)
		vm, ok := manifest.VMs[name].(map[string]any)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		wantImage := "nico-local/dpu-target"
		if number <= 2 {
			wantImage = "nico-local/dpu-os"
		}
		if vm["image"] != wantImage {
			t.Errorf("%s image = %v, want %s", name, vm["image"], wantImage)
		}
	}
	rendered := string(content)
	for _, required := range []string{"host-link-5", "02:00:00:05:00:04", "MT020000050003", "10.120.0.25/24"} {
		if !strings.Contains(rendered, required) {
			t.Errorf("rendered manifest is missing %q", required)
		}
	}
}

func TestRenderBootstrapStackManifestDefersPXEGuests(t *testing.T) {
	content, err := renderBootstrapStackManifest(5, 2, "/home/devtech1/nico/vm/assets/test/examples/nico-local", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Networks) != 7 {
		t.Fatalf("rendered %d bootstrap networks, want M+2 = 7", len(manifest.Networks))
	}
	if len(manifest.VMs) != 6 {
		t.Fatalf("rendered %d bootstrap VMs, want 2(M-N) = 6", len(manifest.VMs))
	}
	for number := 1; number <= 5; number++ {
		dpuName := "nico-local-dpu-" + strconv.Itoa(number)
		dpuBMCName := "nico-local-dpu-bmc-" + strconv.Itoa(number)
		_, hasDPU := manifest.VMs[dpuName]
		_, hasDPUBMC := manifest.VMs[dpuBMCName]
		wantPresent := number > 2
		if hasDPU != wantPresent || hasDPUBMC != wantPresent {
			t.Errorf("group %d bootstrap DPU/DPU BMC presence = %t/%t, want %t/%t", number, hasDPU, hasDPUBMC, wantPresent, wantPresent)
		}
		hostName := "nico-local-host-" + strconv.Itoa(number)
		if _, ok := manifest.VMs[hostName]; ok {
			t.Errorf("bootstrap manifest retained PXE guest %s", hostName)
		}
		hostBMCName := "nico-local-host-bmc-" + strconv.Itoa(number)
		if _, ok := manifest.VMs[hostBMCName]; ok {
			t.Errorf("bootstrap manifest retained host-dependent guest %s", hostBMCName)
		}
	}
}

func TestRenderStackManifestUsesNativeARM64PXEHosts(t *testing.T) {
	exampleDirectory := "/home/devtech1/nico/vm/assets/test/examples/nico-local"
	content, err := renderStackManifest(3, 0, exampleDirectory, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	if _, present := manifest.Images["nico-local/node"]; present {
		t.Fatal("ARM64 manifest contains the amd64 node image")
	}
	image, ok := manifest.Images["nico-local/node-arm64"].(map[string]any)
	if !ok {
		t.Fatal("ARM64 manifest is missing the ARM64 node image")
	}
	if want := exampleDirectory + "/node-arm64"; image["build"] != want {
		t.Errorf("ARM64 node build = %v, want %s", image["build"], want)
	}
	for number := 1; number <= 3; number++ {
		name := "nico-local-host-" + strconv.Itoa(number)
		vm, ok := manifest.VMs[name].(map[string]any)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		for key, want := range map[string]string{
			"image": "nico-local/node-arm64", "arch": "aarch64", "nic_model": "virtio-net-pci",
			"firmware": "/usr/share/qemu-efi-aarch64/QEMU_EFI.fd",
		} {
			if vm[key] != want {
				t.Errorf("%s %s = %v, want %s", name, key, vm[key], want)
			}
		}
		if vm["memory_mib"] != 16384 {
			t.Errorf("%s memory_mib = %v, want 16384", name, vm["memory_mib"])
		}
		smbios, ok := vm["smbios"].(map[string]any)
		if !ok {
			t.Fatalf("%s smbios = %T, want object", name, vm["smbios"])
		}
		wantSerial := fmt.Sprintf("020000%02d0004", number)
		if smbios["serial"] != wantSerial {
			t.Errorf("%s smbios serial = %v, want %s", name, smbios["serial"], wantSerial)
		}
	}
}

func TestRenderDeferredStackManifestSelectsPXEGuests(t *testing.T) {
	content, err := renderDeferredStackManifest(5, 2, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Networks) != 0 || len(manifest.VMs) != 14 {
		t.Fatalf("deferred manifest has %d networks and %d VMs, want 0 and 14", len(manifest.Networks), len(manifest.VMs))
	}
	for number := 1; number <= 5; number++ {
		hostName := "nico-local-host-" + strconv.Itoa(number)
		host, ok := manifest.VMs[hostName].(map[string]any)
		if !ok || host["image"] != "nico-local/node-arm64" {
			t.Errorf("%s is not selected with its ARM64 image", hostName)
		}
		hostBMCName := "nico-local-host-bmc-" + strconv.Itoa(number)
		hostBMC, ok := manifest.VMs[hostBMCName].(map[string]any)
		if !ok || hostBMC["arch"] != "x86_64" || hostBMC["power_target"] != hostName {
			t.Errorf("%s is not selected with power target %s", hostBMCName, hostName)
		}
		for _, name := range []string{"nico-local-dpu-" + strconv.Itoa(number), "nico-local-dpu-bmc-" + strconv.Itoa(number)} {
			_, present := manifest.VMs[name]
			if present != (number <= 2) {
				t.Errorf("%s presence = %t, want %t", name, present, number <= 2)
			}
		}
		if number <= 2 {
			dpuBMC := manifest.VMs["nico-local-dpu-bmc-"+strconv.Itoa(number)].(map[string]any)
			if dpuBMC["arch"] != "x86_64" {
				t.Errorf("nico-local-dpu-bmc-%d arch = %v, want x86_64", number, dpuBMC["arch"])
			}
		}
	}
}

func TestRenderStackManifestRejectsInvalidPartition(t *testing.T) {
	for _, test := range []struct {
		machines int
		forced   int
	}{{0, 0}, {100, 0}, {3, -1}, {3, 4}} {
		if _, err := renderStackManifest(test.machines, test.forced, "/home/devtech1/nico/vm/assets/test/examples/nico-local", "amd64"); err == nil {
			t.Errorf("renderStackManifest(%d, %d) succeeded", test.machines, test.forced)
		}
	}
	if _, err := renderStackManifest(3, 0, "/opt/nico-local", "riscv64"); err == nil {
		t.Fatal("renderStackManifest accepted an unsupported host architecture")
	}
}

func TestPXEBootDPUsSelectsGeneratedManifestAndRejectsMissingTargets(t *testing.T) {
	manifestContent, err := renderStackManifest(3, 1, "/opt/nico-local", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifestContent), "\n    nico-local-dpu-2:\n") {
		t.Fatal("generated manifest no longer exercises indented VM definitions")
	}

	testDirectory := t.TempDir()
	stateDirectory := filepath.Join(testDirectory, "state")
	if err := os.Mkdir(stateDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(testDirectory, "vm.yaml")
	if err := os.WriteFile(manifestPath, manifestContent, 0o600); err != nil {
		t.Fatal(err)
	}
	pxeScript, err := managedHostAssets.ReadFile("assets/nico-local/pxe-boot-dpus.sh")
	if err != nil {
		t.Fatal(err)
	}
	pxeScriptPath := filepath.Join(testDirectory, "pxe-boot-dpus.sh")
	if err := os.WriteFile(pxeScriptPath, pxeScript, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeVMPath := filepath.Join(testDirectory, "vm")
	fakeVM := `#!/bin/sh
printf '%s\n' "$*" >>"$VM_TEST_LOG"
if [ "$1" = "--state-dir" ]; then
  shift 2
fi
if [ "$1" = "stack" ] && [ "$2" = "up" ]; then
  cp "$4" "$VM_TEST_RECREATE"
fi
`
	if err := os.WriteFile(fakeVMPath, []byte(fakeVM), 0o700); err != nil {
		t.Fatal(err)
	}

	run := func(numbers, machineCount, logPath, recreatePath string) ([]byte, error) {
		command := exec.Command("/bin/sh", pxeScriptPath)
		command.Env = append(os.Environ(),
			"VM_BIN="+fakeVMPath,
			"VM_STATE_DIR="+stateDirectory,
			"VM_TEST_LOG="+logPath,
			"VM_TEST_RECREATE="+recreatePath,
			"NICO_LOCAL_VM_MANIFEST="+manifestPath,
			"NICO_LOCAL_DISCOVERY_WAIT_SECONDS=0",
			"NICO_LOCAL_MACHINE_COUNT="+machineCount,
			"NICO_LOCAL_DPU_NUMBERS="+numbers,
			"NICO_LOCAL_BMC_IMAGE=test-bmc",
			"NICO_LOCAL_DPU_AGENT_IMAGE=test-dpu-agent",
		)
		return command.CombinedOutput()
	}

	logPath := filepath.Join(testDirectory, "success.log")
	recreatePath := filepath.Join(testDirectory, "recreate.yaml")
	if output, err := run("2 3", "3", logPath, recreatePath); err != nil {
		t.Fatalf("PXE DPU rearm failed for generated manifest: %v\n%s", err, output)
	}
	recreateContent, err := os.ReadFile(recreatePath)
	if err != nil {
		t.Fatal(err)
	}
	var recreateManifest stackManifest
	if err := yaml.Unmarshal(recreateContent, &recreateManifest); err != nil {
		t.Fatalf("parse selected DPU manifest: %v\n%s", err, recreateContent)
	}
	if len(recreateManifest.VMs) != 4 {
		t.Fatalf("reconciled manifest has %d VMs, want 4", len(recreateManifest.VMs))
	}
	for _, name := range []string{
		"nico-local-dpu-2", "nico-local-dpu-bmc-2",
		"nico-local-dpu-3", "nico-local-dpu-bmc-3",
	} {
		if _, ok := recreateManifest.VMs[name]; !ok {
			t.Errorf("selected manifest is missing %s", name)
		}
	}
	for _, name := range []string{"nico-local-dpu-1", "nico-local-dpu-bmc-1"} {
		if _, ok := recreateManifest.VMs[name]; ok {
			t.Errorf("selected manifest unexpectedly includes %s", name)
		}
	}
	for bmc, target := range map[string]string{
		"nico-local-dpu-bmc-2": "nico-local-dpu-2",
		"nico-local-dpu-bmc-3": "nico-local-dpu-3",
	} {
		definition, ok := recreateManifest.VMs[bmc].(map[string]any)
		if !ok {
			t.Fatalf("%s definition has type %T, want map", bmc, recreateManifest.VMs[bmc])
		}
		if got, _ := definition["power_target"].(string); got != target {
			t.Errorf("%s power_target = %q, want %q", bmc, got, target)
		}
	}

	missingLogPath := filepath.Join(testDirectory, "missing.log")
	output, err := run("4", "4", missingLogPath, filepath.Join(testDirectory, "missing-recreate.yaml"))
	if err == nil {
		t.Fatalf("PXE DPU rearm accepted a missing target:\n%s", output)
	}
	for _, message := range []string{
		"requested DPU definition missing from VM manifest: nico-local-dpu-4",
		"failed to select every requested DPU",
	} {
		if !strings.Contains(string(output), message) {
			t.Errorf("missing-target failure did not contain %q:\n%s", message, output)
		}
	}
	missingLog, err := os.ReadFile(missingLogPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if strings.Contains(string(missingLog), "stack down") || strings.Contains(string(missingLog), "stack up") {
		t.Fatalf("missing-target failure mutated VM state:\n%s", missingLog)
	}
}
