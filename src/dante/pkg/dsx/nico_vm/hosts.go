// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// RecreateHostsRequest recreates selected managed-host guests against the
// manifest that deploy-nico-vms would generate from the same inputs. It is
// the path for recreate-class host changes (machine_type for nested
// virtualization, memory, firmware) that the vm tool refuses to apply to an
// existing guest; DPUs, BMCs, networks and NICo attachment are untouched.
type RecreateHostsRequest struct {
	WorkingDirectory string
	// HostNumbers selects hosts; empty means every managed host.
	HostNumbers          []int
	Machines             int
	ForceInject          int
	NestedVirtualization bool
	BMCImage             string
	DPUAgentImage        string
	DHCPServerImage      string
	SudoPassword         string
	// ExpectedDiskGiB is the root disk virtual size every recreated blank host
	// must have (the blank-host image is rebuilt first). 0 means the default
	// (BlankHostDiskGiB, the size blank-host/Image.pkr.hcl creates); a negative
	// value disables the check.
	ExpectedDiskGiB int
	// ExpectedQEMU, when set, is the system emulator every recreated host must
	// run on (resolved through symlinks); the vm daemon's environment must
	// already carry the matching VM_QEMU_SYSTEM_AARCH64 override.
	ExpectedQEMU string
}

// HostQEMU reports the QEMU a recreated host runs on.
type HostQEMU struct {
	Host        string `yaml:"host" json:"host"`
	Executable  string `yaml:"executable" json:"executable"`
	MachineType string `yaml:"machine_type" json:"machine_type"`
}

// RecreateHostsResult reports the recreated hosts.
type RecreateHostsResult struct {
	Hosts       []string
	MachineType string
	StackPath   string
	QEMU        []HostQEMU
}

// RecreateHosts removes the selected host guests, re-renders and stages the
// stack manifests exactly as Deploy does, brings the stack up (which only
// recreates the removed hosts), performs the blank-host first-boot sequence
// on ARM64, verifies each host's QEMU command line, and refreshes the
// deploy-nico-vms completion markers so the deployment is consistent again.
func (c Client) RecreateHosts(req RecreateHostsRequest) (RecreateHostsResult, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	if req.Machines == 0 {
		req.Machines = defaultMachineCount
	}
	if err := validateMachinePartition(req.Machines, req.ForceInject); err != nil {
		return RecreateHostsResult{}, err
	}
	numbers := append([]int(nil), req.HostNumbers...)
	if len(numbers) == 0 {
		for number := 1; number <= req.Machines; number++ {
			numbers = append(numbers, number)
		}
	}
	sort.Ints(numbers)
	seen := make(map[int]bool, len(numbers))
	names := make([]string, 0, len(numbers))
	for _, number := range numbers {
		if number < 1 || number > req.Machines {
			return RecreateHostsResult{}, fmt.Errorf("recreate NICo hosts: host number %d is outside 1..%d", number, req.Machines)
		}
		if seen[number] {
			return RecreateHostsResult{}, fmt.Errorf("recreate NICo hosts: host number %d is selected twice", number)
		}
		seen[number] = true
		names = append(names, strconv.Itoa(number))
	}
	if strings.TrimSpace(req.BMCImage) == "" {
		req.BMCImage = "10.0.2.2:5000/nico/bmc-mock:nico-local"
	}
	if strings.TrimSpace(req.DPUAgentImage) == "" {
		req.DPUAgentImage = "192.168.49.1:5000/nico/forge-dpu-agent:nico-local"
	}
	if strings.TrimSpace(req.DHCPServerImage) == "" {
		req.DHCPServerImage = "192.168.49.1:5000/nico/forge-dhcp-server:nico-local"
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	hostArchitecture, err := c.targetArchitecture()
	if err != nil {
		return RecreateHostsResult{}, err
	}
	exampleDirectory := path.Join(assetDirectory, "examples", "nico-local")
	// Stage all three manifests under the names Deploy uses so its digests
	// agree with the recreated stack.
	manifest, err := renderStackManifest(req.Machines, req.ForceInject, exampleDirectory, hostArchitecture, req.NestedVirtualization)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	stackPath, err := c.stageStackManifest(workingDirectory, "vm.yaml", manifest)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	bootstrapManifest, err := renderBootstrapStackManifest(req.Machines, req.ForceInject, exampleDirectory, hostArchitecture, req.NestedVirtualization)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	if _, err := c.stageStackManifest(workingDirectory, "bootstrap-vm.yaml", bootstrapManifest); err != nil {
		return RecreateHostsResult{}, err
	}
	deferredManifest, err := renderDeferredStackManifest(req.Machines, req.ForceInject, hostArchitecture)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	if _, err := c.stageStackManifest(workingDirectory, "deferred-vm.yaml", deferredManifest); err != nil {
		return RecreateHostsResult{}, err
	}
	hostManifest, err := renderHostStackManifest(numbers, req.ForceInject, hostArchitecture)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	hostStackPath, err := c.stageStackManifest(workingDirectory, "recreate-hosts-vm.yaml", hostManifest)
	if err != nil {
		return RecreateHostsResult{}, err
	}
	expectedMachineType, expectedCPU := "", ""
	if req.NestedVirtualization && hostArchitecture == "arm64" {
		expectedMachineType = nestedVirtualizationMachineType
		expectedCPU = nestedVirtualizationCPUModel
	}
	stateDirectory := path.Join(workingDirectory, "state")
	env := map[string]string{
		"VM_BIN":                         path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":                   stateDirectory,
		"NICO_VM_PHASE_DIR":              path.Join(stateDirectory, "dante-phases"),
		"NICO_VM_ASSET_SHA256":           path.Base(assetDirectory),
		"NICO_LOCAL_VM_MANIFEST":         stackPath,
		"NICO_LOCAL_HOSTS_MANIFEST":      hostStackPath,
		"NICO_LOCAL_EXPECT_QEMU":         strings.TrimSpace(req.ExpectedQEMU),
		"NICO_LOCAL_HOST_NUMBERS":        strings.Join(names, " "),
		"NICO_LOCAL_MACHINE_COUNT":       strconv.Itoa(req.Machines),
		"NICO_LOCAL_FORCE_INJECT":        strconv.Itoa(req.ForceInject),
		"NICO_LOCAL_EXPECT_MACHINE_TYPE": expectedMachineType,
		"NICO_LOCAL_EXPECT_CPU":          expectedCPU,
		"NICO_LOCAL_EXPECT_DISK_GIB":     expectedDiskGiB(req.ExpectedDiskGiB),
		"NICO_LOCAL_BMC_IMAGE":           req.BMCImage,
		"NICO_LOCAL_DPU_AGENT_IMAGE":     req.DPUAgentImage,
		"NICO_LOCAL_DHCP_SERVER_IMAGE":   req.DHCPServerImage,
		"SUDO_PASSWORD":                  req.SudoPassword,
	}
	script := fmt.Sprintf("%s\n", shellQuote(path.Join(exampleDirectory, "recreate-hosts.sh")))
	output, err := c.runWithEnv(script, env)
	if err != nil {
		return RecreateHostsResult{}, fmt.Errorf("recreate NICo host VMs: %w", err)
	}
	result := RecreateHostsResult{MachineType: expectedMachineType, StackPath: stackPath}
	for _, number := range numbers {
		host := fmt.Sprintf("nico-local-host-%d", number)
		result.Hosts = append(result.Hosts, host)
		result.QEMU = append(result.QEMU, HostQEMU{
			Host:        host,
			Executable:  markerValue(output, fmt.Sprintf("DANTE_HOST_QEMU_%d", number)),
			MachineType: markerValue(output, fmt.Sprintf("DANTE_HOST_MACHINE_%d", number)),
		})
	}
	return result, nil
}

// BlankHostDiskGiB is the virtual size blank-host/Image.pkr.hcl gives the
// managed hosts' root disk (qemu-img create ... 128G).
const BlankHostDiskGiB = 128

func expectedDiskGiB(requested int) string {
	switch {
	case requested < 0:
		return ""
	case requested == 0:
		return strconv.Itoa(BlankHostDiskGiB)
	default:
		return strconv.Itoa(requested)
	}
}
