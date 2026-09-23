// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestVerifyVPCRejectsUnavailableEndpoint(t *testing.T) {
	for _, broken := range []bool{false, true} {
		t.Run(strconv.FormatBool(broken), func(t *testing.T) {
			dir := t.TempDir()
			script, err := managedHostAssets.ReadFile("assets/nico-local/verify-vpc.sh")
			if err != nil {
				t.Fatal(err)
			}
			scriptPath := filepath.Join(dir, "verify-vpc.sh")
			if err := os.WriteFile(scriptPath, script, 0o700); err != nil {
				t.Fatal(err)
			}
			fakeVM := `#!/bin/sh
shift 3
machine=$1
export VM_TEST_MACHINE=$machine
shift 2
case "$machine" in
  nico-local-dpu-1|nico-local-dpu-2) [ "$1" != sh ] || echo 60005; exit 0 ;;
  nico-local-dpu-3) [ "$1" != sh ] || echo 60006; exit 0 ;;
  nico-local-host-3) [ "$BROKEN_ENDPOINT" != true ] || exit 255 ;;
esac
exec "$@"
`
			fakePing := `#!/bin/sh
for arg do destination=$arg; done
case "$destination" in
  10.123.0.12) exit 0 ;;
  10.123.0.13) [ "$VM_TEST_MACHINE" = nico-local-host-3 ]; exit $? ;;
  *) exit 1 ;;
esac
`
			for name, content := range map[string]string{"vm": fakeVM, "ping": fakePing} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command("sh", scriptPath)
			command.Env = append(os.Environ(), "VM_BIN="+filepath.Join(dir, "vm"), "PATH="+dir+":"+os.Getenv("PATH"), "NICO_LOCAL_VPC_WAIT_SECONDS=0", "BROKEN_ENDPOINT="+strconv.FormatBool(broken))
			output, err := command.CombinedOutput()
			if (err != nil) != broken {
				t.Fatalf("broken endpoint %t: error %v, output %s", broken, err, output)
			}
		})
	}
}

func TestRenderStackManifestScalesAndPartitionsManagedHosts(t *testing.T) {
	exampleDirectory := "/home/devtech1/nico/vm/assets/test/examples/nico-local"
	content, err := renderStackManifest(5, 2, exampleDirectory, "amd64", false)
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
	content, err := renderBootstrapStackManifest(5, 2, "/home/devtech1/nico/vm/assets/test/examples/nico-local", "amd64", false)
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
	content, err := renderStackManifest(3, 0, exampleDirectory, "arm64", false)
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
	image, ok := manifest.Images["nico-local/blank-host"].(map[string]any)
	if !ok {
		t.Fatal("ARM64 manifest is missing the ARM64 node image")
	}
	if want := exampleDirectory + "/blank-host"; image["build"] != want {
		t.Errorf("ARM64 node build = %v, want %s", image["build"], want)
	}
	for number := 1; number <= 3; number++ {
		name := "nico-local-host-" + strconv.Itoa(number)
		vm, ok := manifest.VMs[name].(map[string]any)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		for key, want := range map[string]string{
			"image": "nico-local/blank-host", "arch": "aarch64", "nic_model": "virtio-net-pci",
			"firmware": "/usr/share/qemu-efi-aarch64/QEMU_EFI.fd",
		} {
			if vm[key] != want {
				t.Errorf("%s %s = %v, want %s", name, key, vm[key], want)
			}
		}
		if vm["memory_mib"] != 16384 {
			t.Errorf("%s memory_mib = %v, want 16384", name, vm["memory_mib"])
		}
		if _, present := vm["env"]; present {
			t.Errorf("%s must not contain preconfigured tenant settings", name)
		}
		nics := vm["nics"].([]any)
		if len(nics) != 1 || nics[0].(map[string]any)["network"] != fmt.Sprintf("host-link-%d", number) || nics[0].(map[string]any)["mac"] != fmt.Sprintf("02:00:00:%02x:00:02", number) {
			t.Errorf("%s must boot through its DPU with its managed-host MAC: %v", name, nics)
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
		wantImage := "nico-local/node-arm64"
		if number > 2 {
			wantImage = "nico-local/blank-host"
		}
		if !ok || host["image"] != wantImage {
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
		if _, err := renderStackManifest(test.machines, test.forced, "/home/devtech1/nico/vm/assets/test/examples/nico-local", "amd64", false); err == nil {
			t.Errorf("renderStackManifest(%d, %d) succeeded", test.machines, test.forced)
		}
	}
	if _, err := renderStackManifest(3, 0, "/opt/nico-local", "riscv64", false); err == nil {
		t.Fatal("renderStackManifest accepted an unsupported host architecture")
	}
}

func TestPXEBootDPUsUsesRedfishPowerControl(t *testing.T) {
	testDirectory := t.TempDir()
	stateDirectory := filepath.Join(testDirectory, "state")
	if err := os.MkdirAll(stateDirectory, 0o755); err != nil {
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
if [ "$1" = "shell" ] && echo "$2" | grep -q '^nico-local-dpu-[0-9][0-9]*$'; then
  if [ "$4" = "test" ]; then
    exit 1
  fi
  printf 'aarch64\n'
fi
`
	if err := os.WriteFile(fakeVMPath, []byte(fakeVM), 0o700); err != nil {
		t.Fatal(err)
	}
	// The production script uses GNU timeout for guest probes. The fake VM
	// returns immediately; keep the probes executable on hosts without it.
	fakeTimeout := "#!/bin/sh\n[ \"$1\" = 5 ] || exit 2\nshift\nexec \"$@\"\n"
	if err := os.WriteFile(filepath.Join(testDirectory, "timeout"), []byte(fakeTimeout), 0o700); err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(testDirectory, "success.log")
	command := exec.Command("/bin/sh", pxeScriptPath)
	command.Env = append(os.Environ(),
		"PATH="+testDirectory+":"+os.Getenv("PATH"),
		"VM_BIN="+fakeVMPath,
		"VM_STATE_DIR="+stateDirectory,
		"VM_TEST_LOG="+logPath,
		"NICO_LOCAL_DISCOVERY_WAIT_SECONDS=0",
		"NICO_LOCAL_MACHINE_COUNT=3",
		"NICO_LOCAL_DPU_NUMBERS=2 3",
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("PXE DPU Redfish restart failed: %v\n%s", err, output)
	}
	logContent, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	log := string(logContent)
	for _, required := range []string{
		"shell nico-local-dpu-2 -- uname -m",
		"shell nico-local-dpu-2 -- test -f /run/vm-behavioral-dpu-ready",
		"shell nico-local-dpu-bmc-2 -- curl",
		"shell nico-local-dpu-bmc-3 -- curl",
		"/redfish/v1/Systems/Bluefield/Actions/ComputerSystem.Reset",
	} {
		if !strings.Contains(log, required) {
			t.Errorf("PXE DPU Redfish log is missing %q:\n%s", required, log)
		}
	}
	if strings.Contains(log, "stack down") || strings.Contains(log, "stack up") {
		t.Fatalf("PXE DPU restart recreated guests:\n%s", log)
	}
}

func TestRenderStackManifestNestedVirtualizationOnlyTouchesARM64Hosts(t *testing.T) {
	exampleDirectory := "/home/devtech1/nico/vm/assets/test/examples/nico-local"
	for _, phase := range []struct {
		name   string
		render func() ([]byte, error)
	}{
		{"full", func() ([]byte, error) { return renderStackManifest(2, 1, exampleDirectory, "arm64", true) }},
		{"bootstrap", func() ([]byte, error) { return renderBootstrapStackManifest(2, 1, exampleDirectory, "arm64", true) }},
	} {
		content, err := phase.render()
		if err != nil {
			t.Fatal(err)
		}
		var manifest stackManifest
		if err := yaml.Unmarshal(content, &manifest); err != nil {
			t.Fatal(err)
		}
		for name, value := range manifest.VMs {
			vm := value.(map[string]any)
			machineType, present := vm["machine_type"]
			isHost := strings.HasPrefix(name, "nico-local-host-") && !strings.Contains(name, "-bmc-")
			switch {
			case isHost && machineType != "virt,virtualization=on":
				t.Errorf("%s %s machine_type = %v, want virt,virtualization=on", phase.name, name, machineType)
			case isHost && vm["firmware"] != "/opt/qemu-efi-aarch64/QEMU_EFI.fd":
				t.Errorf("%s %s firmware = %v, want the nested-virt edk2 image", phase.name, name, vm["firmware"])
			case isHost && vm["cpu_model"] != "host,sve=off":
				t.Errorf("%s %s cpu_model = %v, want host,sve=off (nested KVM lacks ZCR_EL2 emulation)", phase.name, name, vm["cpu_model"])
			case !isHost && vm["cpu_model"] == "host,sve=off":
				t.Errorf("%s %s must keep its own CPU model", phase.name, name)
			case !isHost && vm["firmware"] == "/opt/qemu-efi-aarch64/QEMU_EFI.fd":
				t.Errorf("%s %s must keep the distro firmware", phase.name, name)
			case !isHost && present:
				t.Errorf("%s %s must not carry a machine_type (only managed hosts run nested guests): %v", phase.name, name, machineType)
			}
		}
	}
	for _, architecture := range []string{"amd64", "arm64"} {
		content, err := renderStackManifest(2, 1, exampleDirectory, architecture, architecture == "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), "machine_type") {
			t.Errorf("%s manifest (nested=%v) carries machine_type: q35 has no virtualization option and the flag is off on arm64", architecture, architecture == "amd64")
		}
	}
}
