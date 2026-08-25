// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// DefaultManagedHostTopology returns the identities encoded in the embedded
// nico-local VM stack. Callers receive a new slice on every invocation.
func DefaultManagedHostTopology() []ManagedHostTopology {
	result := make([]ManagedHostTopology, 0, 3)
	for number := 1; number <= 3; number++ {
		result = append(result, ManagedHostTopology{
			Number: number, HostName: fmt.Sprintf("nico-local-host-%d", number),
			DPUName: fmt.Sprintf("nico-local-dpu-%d", number), HostBMCName: fmt.Sprintf("nico-local-host-bmc-%d", number),
			BMCMACAddress: fmt.Sprintf("02:00:00:%02d:00:04", number),
			ChassisSerial: fmt.Sprintf("020000%02d0004", number), DPUSerial: fmt.Sprintf("MT020000%02d0003", number),
		})
	}
	return result
}

// RearmDPUs performs the one state-changing VM phase needed to put selected
// blank DPU disks into the NICo PXE flow. It contains no polling sleeps.
func (c Client) RearmDPUs(req RearmDPUsRequest) error {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return err
	}
	numbers, err := normalizeDPUNumbers(req.DPUNumbers)
	if err != nil {
		return err
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.BMCImage) == "" {
		req.BMCImage = "10.0.2.2:5000/nico/bmc-mock:nico-local"
	}
	if strings.TrimSpace(req.DPUAgentImage) == "" {
		req.DPUAgentImage = "10.0.2.2:5000/nico/forge-dpu-agent:nico-local"
	}
	env := map[string]string{
		"VM_BIN":                            path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":                      path.Join(workingDirectory, "state"),
		"NICO_LOCAL_DISCOVERY_WAIT_SECONDS": "0",
		"NICO_LOCAL_DPU_NUMBERS":            numbers,
		"NICO_LOCAL_BMC_IMAGE":              req.BMCImage,
		"NICO_LOCAL_DPU_AGENT_IMAGE":        req.DPUAgentImage,
	}
	script := fmt.Sprintf("%s\n", shellQuote(path.Join(assetDirectory, "examples", "nico-local", "pxe-boot-dpus.sh")))
	if _, err := c.runWithEnv(script, env); err != nil {
		return fmt.Errorf("re-arm NICo DPU VMs for PXE: %w", err)
	}
	return nil
}

// ObserveDPUAgent performs one immediate readiness observation without sleeping.
func (c Client) ObserveDPUAgent(workingDirectory string, number int) (DPUAgentObservation, error) {
	workingDirectory, err := validateWorkingDirectory(workingDirectory)
	if err != nil {
		return DPUAgentObservation{}, err
	}
	if err := validateMachineNumber(number); err != nil {
		return DPUAgentObservation{}, err
	}
	name := fmt.Sprintf("nico-local-dpu-%d", number)
	if dante_exec.DefaultExecMode == "dry-run" {
		_, err := c.run("# DPU agent readiness would be observed once\n")
		return DPUAgentObservation{Number: number, Name: name, MachineID: fmt.Sprintf("dry-run-dpu-machine-%d", number), Ready: true}, err
	}
	script := fmt.Sprintf(`
vm_binary=%s
state_directory=%s
machine=%s
"${vm_binary}" --state-dir "${state_directory}" shell "${machine}" -- sh -ec '
  test -f /run/nico-hardware-shim-ready
  systemctl is-active --quiet nico-hardware-shim.service
  systemctl is-active --quiet vm-nico-dhcp-server.service
  systemctl is-active --quiet vm-nico-dpu-agent.service
  ip -4 -o address show dev admin0 | grep -F "inet 192.168.49." >/dev/null
  machine_id=$(sudo -n openssl x509 -in /opt/forge/machine_cert.pem -noout -ext subjectAltName |
    sed -n "s|.*URI:spiffe://[^/]*/[^/]*/machine/\([a-z0-9]*\).*|\1|p")
  test -n "$machine_id"
  printf "DANTE_DPU_MACHINE_ID=%%s\n" "$machine_id"
'
`, shellQuote(path.Join(workingDirectory, "bin", "vm")), shellQuote(path.Join(workingDirectory, "state")), shellQuote(name))
	output, err := c.run(script)
	if err != nil {
		return DPUAgentObservation{Number: number, Name: name}, fmt.Errorf("observe %s agent readiness: %w", name, err)
	}
	machineID := markerValue(output, "DANTE_DPU_MACHINE_ID")
	if machineID == "" {
		return DPUAgentObservation{Number: number, Name: name}, fmt.Errorf("observe %s agent readiness: NICo-issued machine ID was empty", name)
	}
	return DPUAgentObservation{Number: number, Name: name, MachineID: machineID, Ready: true}, nil
}

// ObserveHostBoot performs one immediate host boot-ID and boundary observation.
// previousBootID is used only to make dry-run convergence explicit.
func (c Client) ObserveHostBoot(workingDirectory string, number int, previousBootID string) (HostBootObservation, error) {
	workingDirectory, err := validateWorkingDirectory(workingDirectory)
	if err != nil {
		return HostBootObservation{}, err
	}
	if err := validateMachineNumber(number); err != nil {
		return HostBootObservation{}, err
	}
	name := fmt.Sprintf("nico-local-host-%d", number)
	if dante_exec.DefaultExecMode == "dry-run" {
		_, err := c.run("# host boot identity would be observed once\n")
		bootID := "dry-run-boot-before"
		if previousBootID != "" {
			bootID = "dry-run-boot-after"
		}
		return HostBootObservation{Number: number, Name: name, BootID: bootID, Ready: true}, err
	}
	script := fmt.Sprintf(`
vm_binary=%s
state_directory=%s
machine=%s
"${vm_binary}" --state-dir "${state_directory}" shell "${machine}" -- sh -ec '
  test -f /run/vm-nico-local-node-ready
  boot_id=$(cat /proc/sys/kernel/random/boot_id)
  test -n "$boot_id"
  printf "DANTE_HOST_BOOT_ID=%%s\n" "$boot_id"
'
`, shellQuote(path.Join(workingDirectory, "bin", "vm")), shellQuote(path.Join(workingDirectory, "state")), shellQuote(name))
	output, err := c.run(script)
	if err != nil {
		return HostBootObservation{Number: number, Name: name}, fmt.Errorf("observe %s boot readiness: %w", name, err)
	}
	bootID := markerValue(output, "DANTE_HOST_BOOT_ID")
	if bootID == "" {
		return HostBootObservation{Number: number, Name: name}, fmt.Errorf("observe %s boot readiness: boot ID was empty", name)
	}
	return HostBootObservation{Number: number, Name: name, BootID: bootID, Ready: true}, nil
}

func normalizeDPUNumbers(numbers []int) (string, error) {
	if len(numbers) == 0 {
		numbers = []int{1, 2, 3}
	}
	seen := make(map[int]bool, len(numbers))
	values := make([]string, 0, len(numbers))
	for _, number := range numbers {
		if err := validateMachineNumber(number); err != nil {
			return "", err
		}
		if seen[number] {
			continue
		}
		seen[number] = true
		values = append(values, strconv.Itoa(number))
	}
	return strings.Join(values, " "), nil
}

func validateMachineNumber(number int) error {
	if number < 1 || number > 3 {
		return fmt.Errorf("NICo local machine number must be 1, 2, or 3")
	}
	return nil
}
