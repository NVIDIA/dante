// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"gopkg.in/yaml.v3"
)

type stackManifest struct {
	Name     string         `yaml:"name"`
	Images   map[string]any `yaml:"images"`
	Networks map[string]any `yaml:"networks"`
	VMs      map[string]any `yaml:"vms"`
}

// nestedVirtualizationMachineType is the QEMU machine for ARM64 managed hosts
// whose guests must themselves run KVM (VMaaS tenant workers): virt with the
// virtual EL2 exposed. It needs a host kernel booted with kvm-arm.mode=nested
// and QEMU 10.1.0 or newer (see vmaas.InstallHostQEMU); the vm daemon appends
// accel=kvm. x86_64 hosts need no machine option: KVM exposes VMX/SVM to a
// -cpu host guest when the kvm_intel/kvm_amd nested parameter is on.
const nestedVirtualizationMachineType = "virt,virtualization=on"

// nestedVirtualizationFirmware is the edk2 image installed by
// install-vmaas-host-qemu (vmaas.HostFirmwarePath). The distro's 24.04 edk2
// (2024.02) faults with a Synchronous Exception as soon as it is entered at
// EL2 under KVM nested virtualization; 2025.11+ boots.
const nestedVirtualizationFirmware = "/opt/qemu-efi-aarch64/QEMU_EFI.fd"

// nestedVirtualizationCPUModel hides SVE from nested-virt hosts. A guest
// kernel entered at EL2 (Ubuntu 6.8 NKE imager, node image) writes ZCR_EL2
// during boot; the 6.17 host's nested KVM does not emulate it
// (WARN at arch/arm64/include/asm/kvm_emulate.h:596 perform_access, ESR ISS
// 0x310424 = S3_4_C1_C2_0) and the guest dies before its console is up.
// With sve=off the same imager boots to systemd. The scout kernel never
// touches the register, which is why discovery boots worked regardless.
const nestedVirtualizationCPUModel = "host,sve=off"

func renderStackManifest(machineCount, forceInject int, exampleDirectory, hostArchitecture string, nestedVirtualization bool) ([]byte, error) {
	return renderStackManifestForPhase(machineCount, forceInject, exampleDirectory, hostArchitecture, nestedVirtualization, false)
}

// renderBootstrapStackManifest omits hosts, their BMCs, and directly injected DPU guests.
// The remaining guests create the complete network topology so NICo can attach
// to it before the omitted guests perform their one-shot first boot.
func renderBootstrapStackManifest(machineCount, forceInject int, exampleDirectory, hostArchitecture string, nestedVirtualization bool) ([]byte, error) {
	return renderStackManifestForPhase(machineCount, forceInject, exampleDirectory, hostArchitecture, nestedVirtualization, true)
}

// renderDeferredStackManifest selects the one-shot PXE guests. It is used to
// discard an incomplete prior first boot without disturbing the networks or
// the lifecycle-onboarded DPU population.
func renderDeferredStackManifest(machineCount, forceInject int, hostArchitecture string) ([]byte, error) {
	if err := validateMachinePartition(machineCount, forceInject); err != nil {
		return nil, err
	}
	if hostArchitecture != "amd64" && hostArchitecture != "arm64" {
		return nil, fmt.Errorf("NICo VM host architecture must be amd64 or arm64")
	}
	result := stackManifest{
		Name: "nico-local", Images: map[string]any{}, Networks: map[string]any{},
		VMs: make(map[string]any, machineCount*2+forceInject*2),
	}
	hostImage := "nico-local/node"
	if hostArchitecture == "arm64" {
		hostImage = "nico-local/node-arm64"
	}
	for number := 1; number <= machineCount; number++ {
		hostName := fmt.Sprintf("nico-local-host-%d", number)
		result.VMs[hostName] = map[string]any{"image": hostImage}
		if hostArchitecture == "arm64" && number > forceInject {
			result.VMs[hostName] = map[string]any{"image": "nico-local/blank-host"}
		}
		result.VMs[fmt.Sprintf("nico-local-host-bmc-%d", number)] = map[string]any{
			"image": "nico-local/bmc", "arch": "x86_64", "power_target": hostName,
		}
	}
	for number := 1; number <= forceInject; number++ {
		result.VMs[fmt.Sprintf("nico-local-dpu-%d", number)] = map[string]any{"image": "nico-local/dpu-os"}
		result.VMs[fmt.Sprintf("nico-local-dpu-bmc-%d", number)] = map[string]any{"image": "nico-local/bmc", "arch": "x86_64"}
	}
	rendered, err := yaml.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("render deferred NICo VM manifest: %w", err)
	}
	header := "# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n# SPDX-License-Identifier: Apache-2.0\n\n"
	return append([]byte(header), rendered...), nil
}

// renderHostStackManifest lists only the selected managed hosts (image stubs,
// no networks) so `vm stack down -f` scopes removal to those guests: the
// stack's other machines are reported as orphans and left running, and the
// registration survives. This is the only supported way to remove
// stack-owned machines (`vm rm` refuses them).
func renderHostStackManifest(numbers []int, forceInject int, hostArchitecture string) ([]byte, error) {
	if hostArchitecture != "amd64" && hostArchitecture != "arm64" {
		return nil, fmt.Errorf("NICo VM host architecture must be amd64 or arm64")
	}
	if len(numbers) == 0 {
		return nil, fmt.Errorf("at least one managed host must be selected")
	}
	result := stackManifest{Name: "nico-local", Images: map[string]any{}, Networks: map[string]any{}, VMs: make(map[string]any, len(numbers))}
	hostImage := "nico-local/node"
	if hostArchitecture == "arm64" {
		hostImage = "nico-local/node-arm64"
	}
	for _, number := range numbers {
		if number < 1 {
			return nil, fmt.Errorf("managed host numbers must be positive")
		}
		image := hostImage
		if hostArchitecture == "arm64" && number > forceInject {
			image = "nico-local/blank-host"
		}
		result.VMs[fmt.Sprintf("nico-local-host-%d", number)] = map[string]any{"image": image}
	}
	rendered, err := yaml.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("render NICo host VM manifest: %w", err)
	}
	header := "# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n# SPDX-License-Identifier: Apache-2.0\n\n"
	return append([]byte(header), rendered...), nil
}

func renderStackManifestForPhase(machineCount, forceInject int, exampleDirectory, hostArchitecture string, nestedVirtualization, deferForced bool) ([]byte, error) {
	if err := validateMachinePartition(machineCount, forceInject); err != nil {
		return nil, err
	}
	if hostArchitecture != "amd64" && hostArchitecture != "arm64" {
		return nil, fmt.Errorf("NICo VM host architecture must be amd64 or arm64")
	}
	content, err := managedHostAssets.ReadFile("assets/nico-local/vm.yaml")
	if err != nil {
		return nil, fmt.Errorf("read embedded NICo VM manifest: %w", err)
	}
	var source stackManifest
	if err := yaml.Unmarshal(content, &source); err != nil {
		return nil, fmt.Errorf("parse embedded NICo VM manifest: %w", err)
	}
	result := stackManifest{
		Name: source.Name, Images: source.Images,
		Networks: map[string]any{"bmc-admin": map[string]any{"mtu": 1500}, "fabric": map[string]any{"mtu": 1500}},
		VMs:      make(map[string]any, machineCount*4),
	}
	nodeImage, nodeBuildDirectory := "nico-local/node", "node"
	if hostArchitecture == "arm64" {
		nodeImage, nodeBuildDirectory = "nico-local/node-arm64", "node-arm64"
		delete(result.Images, "nico-local/node")
	} else {
		delete(result.Images, "nico-local/node-arm64")
	}
	for imageName, buildDirectory := range map[string]string{
		nodeImage:               nodeBuildDirectory,
		"nico-local/bmc":        "bmc",
		"nico-local/dpu-target": "dpu-target",
	} {
		image, ok := result.Images[imageName].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("embedded NICo VM manifest image %s is not an object", imageName)
		}
		image["build"] = path.Join(exampleDirectory, buildDirectory)
	}
	baseNames := []string{"nico-local-host-1", "nico-local-dpu-1", "nico-local-host-bmc-1", "nico-local-dpu-bmc-1"}
	if hostArchitecture == "arm64" && forceInject < machineCount {
		result.Images["nico-local/blank-host"] = map[string]any{"build": path.Join(exampleDirectory, "blank-host")}
		if forceInject == 0 {
			delete(result.Images, nodeImage)
		}
	}
	for number := 1; number <= machineCount; number++ {
		result.Networks[fmt.Sprintf("host-link-%d", number)] = map[string]any{"mtu": 1500}
		for _, baseName := range baseNames {
			if deferForced && strings.HasPrefix(baseName, "nico-local-host-") {
				continue
			}
			if deferForced && number <= forceInject && (baseName == "nico-local-dpu-1" || baseName == "nico-local-dpu-bmc-1") {
				continue
			}
			base, ok := source.VMs[baseName]
			if !ok {
				return nil, fmt.Errorf("embedded NICo VM manifest is missing %s", baseName)
			}
			clone, err := cloneYAMLValue(base)
			if err != nil {
				return nil, fmt.Errorf("clone %s: %w", baseName, err)
			}
			name := numberedVMName(baseName, number)
			vm, ok := rewriteNumberedValue(clone, number).(map[string]any)
			if !ok {
				return nil, fmt.Errorf("embedded NICo VM %s is not an object", baseName)
			}
			if strings.HasPrefix(baseName, "nico-local-dpu-") && !strings.Contains(baseName, "-bmc-") {
				if number <= forceInject {
					vm["image"] = "nico-local/dpu-os"
				}
				setEnvironmentValue(vm, "DPU_FABRIC_PEER_IPS", dpuFabricPeers(machineCount, number))
				if hostArchitecture == "arm64" && number > forceInject {
					setEnvironmentValue(vm, "DPU_FABRIC_PEER_IPS", "10.120.0.1")
				}
			}
			if hostArchitecture == "arm64" && strings.HasPrefix(baseName, "nico-local-host-") && !strings.Contains(baseName, "-bmc-") {
				vm["image"] = nodeImage
				vm["arch"] = "aarch64"
				vm["memory_mib"] = 16384
				vm["nic_model"] = "virtio-net-pci"
				vm["firmware"] = "/usr/share/qemu-efi-aarch64/QEMU_EFI.fd"
				if nestedVirtualization {
					vm["machine_type"] = nestedVirtualizationMachineType
					vm["firmware"] = nestedVirtualizationFirmware
					vm["cpu_model"] = nestedVirtualizationCPUModel
				}
				if number > forceInject {
					vm["image"] = "nico-local/blank-host"
					delete(vm, "env")
					vm["nics"] = []any{map[string]any{"network": fmt.Sprintf("host-link-%d", number), "mac": fmt.Sprintf("02:00:00:%02x:00:02", number)}}
				}
			}
			if strings.Contains(baseName, "-bmc-") {
				setEnvironmentValue(vm, "BMC_INSTANCE_INDEX", strconv.Itoa(number))
				if baseName == "nico-local-host-bmc-1" && hostArchitecture == "arm64" && number > forceInject {
					setEnvironmentValue(vm, "NICO_REDFISH_HOST_MAC", fmt.Sprintf("02:00:00:%02x:00:02", number))
				}
			}
			result.VMs[name] = vm
		}
	}
	rendered, err := yaml.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("render NICo VM manifest: %w", err)
	}
	header := "# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n# SPDX-License-Identifier: Apache-2.0\n\n"
	return append([]byte(header), rendered...), nil
}

func validateMachinePartition(machineCount, forceInject int) error {
	if machineCount < 1 || machineCount > maxMachineCount {
		return fmt.Errorf("machines must be between 1 and %d", maxMachineCount)
	}
	if forceInject < 0 || forceInject > machineCount {
		return fmt.Errorf("force_inject must be between 0 and machines (%d)", machineCount)
	}
	return nil
}

func cloneYAMLValue(value any) (any, error) {
	content, err := yaml.Marshal(value)
	if err != nil {
		return nil, err
	}
	var clone any
	if err := yaml.Unmarshal(content, &clone); err != nil {
		return nil, err
	}
	return clone, nil
}

func rewriteNumberedValue(value any, number int) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = rewriteNumberedValue(child, number)
		}
		return typed
	case []any:
		for index, child := range typed {
			typed[index] = rewriteNumberedValue(child, number)
		}
		return typed
	case string:
		return strings.NewReplacer(
			"nico-local-host-1", fmt.Sprintf("nico-local-host-%d", number),
			"nico-local-dpu-1", fmt.Sprintf("nico-local-dpu-%d", number),
			"host-link-1", fmt.Sprintf("host-link-%d", number),
			"02:00:00:01:", fmt.Sprintf("02:00:00:%02x:", number),
			"MT020000010003", fmt.Sprintf("MT020000%02d0003", number),
			"020000010004", fmt.Sprintf("020000%02d0004", number),
			"52:54:00:21:00:11", fmt.Sprintf("52:54:00:21:00:%02x", 16+number),
			"52:54:00:20:00:21", fmt.Sprintf("52:54:00:20:00:%02x", 32+number),
			"52:54:00:21:00:21", fmt.Sprintf("52:54:00:21:00:%02x", 32+number),
			"10.123.0.11", fmt.Sprintf("10.123.0.%d", 10+number),
			"10.120.0.21", fmt.Sprintf("10.120.0.%d", 20+number),
		).Replace(typed)
	default:
		return value
	}
}

func numberedVMName(base string, number int) string {
	return strings.TrimSuffix(base, "-1") + "-" + strconv.Itoa(number)
}

func setEnvironmentValue(vm map[string]any, name, value string) {
	environment, ok := vm["env"].(map[string]any)
	if !ok {
		return
	}
	entry, ok := environment[name].(map[string]any)
	if !ok {
		return
	}
	entry["value"] = value
}

func dpuFabricPeers(machineCount, self int) string {
	peers := make([]string, 0, machineCount-1)
	for number := 1; number <= machineCount; number++ {
		if number != self {
			peers = append(peers, fmt.Sprintf("10.120.0.%d", 20+number))
		}
	}
	return strings.Join(peers, ",")
}

func (c Client) stageStackManifest(workingDirectory, name string, content []byte) (string, error) {
	target := path.Join(workingDirectory, "state", "dante-phases", name)
	script := fmt.Sprintf("set -eu; target=%s; install -d -m 0755 \"$(dirname \"${target}\")\"; temporary=\"${target}.tmp.$$\"; trap 'rm -f -- \"${temporary}\"' EXIT; umask 022; dd of=\"${temporary}\" status=none; mv -f -- \"${temporary}\" \"${target}\"", shellQuote(target))
	if _, err := dante_ssh.RunCommandStreamingInput(c.sshClient, "bash -c "+shellQuote(script), content); err != nil {
		return "", fmt.Errorf("stage generated NICo VM manifest: %w", err)
	}
	return target, nil
}
