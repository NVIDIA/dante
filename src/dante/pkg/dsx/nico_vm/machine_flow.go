// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const (
	defaultMachineCount = 3
	maxMachineCount     = 99
)

// DefaultManagedHostTopology returns the default three-host topology.
func DefaultManagedHostTopology() []ManagedHostTopology {
	return ManagedHostTopologyForCount(defaultMachineCount, 0)
}

// ManagedHostTopologyForCount returns deterministic identities for a scalable
// nico-local VM stack. The leading forceInject entries use direct registration.
func ManagedHostTopologyForCount(machineCount, forceInject int) []ManagedHostTopology {
	result := make([]ManagedHostTopology, 0, machineCount)
	for number := 1; number <= machineCount; number++ {
		result = append(result, ManagedHostTopology{
			Number: number, HostName: fmt.Sprintf("nico-local-host-%d", number),
			DPUName: fmt.Sprintf("nico-local-dpu-%d", number), HostBMCName: fmt.Sprintf("nico-local-host-bmc-%d", number),
			BMCMACAddress: fmt.Sprintf("02:00:00:%02x:00:04", number), DPUBMCMACAddress: fmt.Sprintf("02:00:00:%02x:00:01", number),
			DPUFactoryMACAddress: fmt.Sprintf("02:00:00:%02x:00:02", number),
			ChassisSerial:        fmt.Sprintf("020000%02d0004", number), DPUSerial: fmt.Sprintf("MT020000%02d0003", number),
			ForceInjected: number <= forceInject,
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
		req.DPUAgentImage = "192.168.49.1:5000/nico/forge-dpu-agent:nico-local"
	}
	if strings.TrimSpace(req.DHCPServerImage) == "" {
		req.DHCPServerImage = "192.168.49.1:5000/nico/forge-dhcp-server:nico-local"
	}
	// Standalone flows can select a group added after the saved deployment.
	// Bound the boot helper by the validated request, not an older phase file.
	machineCount := defaultMachineCount
	for _, number := range req.DPUNumbers {
		machineCount = max(machineCount, number)
	}
	env := map[string]string{
		"VM_BIN":                            path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":                      path.Join(workingDirectory, "state"),
		"NICO_LOCAL_DISCOVERY_WAIT_SECONDS": "0",
		"NICO_LOCAL_DPU_NUMBERS":            numbers,
		"NICO_LOCAL_MACHINE_COUNT":          strconv.Itoa(machineCount),
		"NICO_LOCAL_BMC_IMAGE":              req.BMCImage,
		"NICO_LOCAL_DPU_AGENT_IMAGE":        req.DPUAgentImage,
		"NICO_LOCAL_DHCP_SERVER_IMAGE":      req.DHCPServerImage,
	}
	script := fmt.Sprintf("%s\n", shellQuote(path.Join(assetDirectory, "examples", "nico-local", "pxe-boot-dpus.sh")))
	if _, err := c.runWithEnv(script, env); err != nil {
		return fmt.Errorf("re-arm NICo DPU VMs for PXE: %w", err)
	}
	return nil
}

// RearmHosts prepares selected hosts after DPU enrollment so their one-shot
// firmware PXE attempt reaches NICo, preserving controller-owned power cycles.
func (c Client) RearmHosts(req RearmHostsRequest) error {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return err
	}
	numbers, err := normalizeDPUNumbers(req.HostNumbers)
	if err != nil {
		return err
	}
	preservePowerNumbers := ""
	if len(req.PreservePowerHostNumbers) > 0 {
		preservePowerNumbers, err = normalizeDPUNumbers(req.PreservePowerHostNumbers)
		if err != nil {
			return err
		}
		for _, number := range strings.Fields(preservePowerNumbers) {
			if !strings.Contains(" "+numbers+" ", " "+number+" ") {
				return fmt.Errorf("preserved power host %s is not selected for PXE preparation", number)
			}
		}
	}
	assetDirectory, err := c.stageAssets(workingDirectory)
	if err != nil {
		return err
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
	env := map[string]string{
		"VM_BIN":                                 path.Join(workingDirectory, "bin", "vm"),
		"VM_STATE_DIR":                           path.Join(workingDirectory, "state"),
		"NICO_LOCAL_HOST_NUMBERS":                numbers,
		"NICO_LOCAL_PRESERVE_POWER_HOST_NUMBERS": preservePowerNumbers,
		"NICO_LOCAL_BMC_IMAGE":                   req.BMCImage,
		"NICO_LOCAL_DPU_AGENT_IMAGE":             req.DPUAgentImage,
		"NICO_LOCAL_DHCP_SERVER_IMAGE":           req.DHCPServerImage,
		"SUDO_PASSWORD":                          req.SudoPassword,
	}
	script := fmt.Sprintf("%s\n", shellQuote(path.Join(assetDirectory, "examples", "nico-local", "pxe-boot-hosts.sh")))
	if _, err := c.runWithEnv(script, env); err != nil {
		return fmt.Errorf("re-arm NICo host VMs for PXE: %w", err)
	}
	return nil
}

// WaitForDPUDiscovery waits only for the selected DPUs to obtain the
// Machine-interface IDs required by Forge's direct discovery call.
func (c Client) WaitForDPUDiscovery(req DPUDiscoveryRequest) ([]DPUDiscoveryObservation, error) {
	workingDirectory, err := validateWorkingDirectory(req.WorkingDirectory)
	if err != nil {
		return nil, err
	}
	numbers, err := normalizeDPUNumberSlice(req.DPUNumbers)
	if err != nil {
		return nil, err
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 300
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 3600 {
		return nil, fmt.Errorf("NICo DPU discovery timeout must be between 1 and 3600 seconds")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if _, err := c.run("# selected DPU Machine interface identities would be observed\n"); err != nil {
			return nil, err
		}
		observations := make([]DPUDiscoveryObservation, 0, len(numbers))
		for _, number := range numbers {
			observations = append(observations, DPUDiscoveryObservation{
				Number: number, Name: fmt.Sprintf("nico-local-dpu-%d", number),
				MachineInterfaceID: fmt.Sprintf("00000000-0000-4000-8000-%012d", number), Ready: true,
			})
		}
		return observations, nil
	}

	values := make([]string, 0, len(numbers))
	for _, number := range numbers {
		values = append(values, strconv.Itoa(number))
	}
	script := fmt.Sprintf(`
vm_binary=%s
state_directory=%s
dpu_numbers=%s
deadline=$(( $(date +%%s) + %d ))
while :; do
  pending=
  for number in ${dpu_numbers}; do
    machine="nico-local-dpu-${number}"
    if ! output=$(timeout --signal=TERM --kill-after=2s 20s \
      "${vm_binary}" --state-dir "${state_directory}" shell "${machine}" -- sh -ec '
        test -f /run/vm-behavioral-dpu-ready
        ip -4 -o address show dev admin0 | grep -E "inet 192[.]168[.](49|50)[.]" >/dev/null
        interface_id=$(sudo -n sed -n "s/^DPU_MACHINE_INTERFACE_ID=//p" /etc/vm/environment | tail -n 1)
        case "$interface_id" in
          ????????-????-????-????-????????????) ;;
          *) exit 1 ;;
        esac
        printf "DANTE_DPU_MACHINE_INTERFACE_ID=%%s\n" "$interface_id"
      ' 2>/dev/null); then
      pending="${pending} ${machine}"
      continue
    fi
    interface_id=$(printf '%%s\n' "${output}" | sed -n 's/^DANTE_DPU_MACHINE_INTERFACE_ID=//p' | tail -n 1)
    printf 'DANTE_DPU_DISCOVERY_%%s=%%s\n' "${number}" "${interface_id}"
  done
  [ -z "${pending}" ] && break
  [ "$(date +%%s)" -lt "${deadline}" ] || {
    echo "timed out waiting for directly injected DPU discovery identities:${pending}" >&2
    exit 1
  }
  sleep 5
done
`, shellQuote(path.Join(workingDirectory, "bin", "vm")), shellQuote(path.Join(workingDirectory, "state")), shellQuote(strings.Join(values, " ")), req.TimeoutSeconds)
	output, err := c.run(script)
	if err != nil {
		return nil, fmt.Errorf("wait for directly injected DPU discovery identities: %w", err)
	}
	observations := make([]DPUDiscoveryObservation, 0, len(numbers))
	for _, number := range numbers {
		interfaceID := strings.ToLower(strings.TrimSpace(markerValue(output, fmt.Sprintf("DANTE_DPU_DISCOVERY_%d", number))))
		if _, err := uuid.Parse(interfaceID); err != nil {
			return nil, fmt.Errorf("observe nico-local-dpu-%d discovery identity: invalid NICo Machine interface ID", number)
		}
		observations = append(observations, DPUDiscoveryObservation{
			Number: number, Name: fmt.Sprintf("nico-local-dpu-%d", number), MachineInterfaceID: interfaceID, Ready: true,
		})
	}
	return observations, nil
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
  systemctl is-active --quiet containerd@mgmt.service
  systemctl is-active --quiet kubelet@mgmt.service
  test -f /etc/kubelet.d/doca_hbn.yaml
  sudo -n /usr/local/libexec/nico-shim-health
  systemctl is-active --quiet vm-nico-dpu-scout.service
  systemctl is-active --quiet vm-nico-dhcp-server.service
  systemctl is-active --quiet vm-nico-dpu-agent.service
  test -f /var/lib/vm-nico-scout/completed
  ip -4 -o address show dev admin0 | grep -E "inet 192[.]168[.](49|50)[.]" >/dev/null
  test -s /var/lib/hbn/var/support/forge-dhcp/conf/dhcp.yaml
  test -s /var/lib/hbn/var/support/forge-dhcp/conf/host.yaml
  sudo -n openssl verify -CAfile /opt/forge/forge_root.pem /opt/forge/machine_cert.pem >/dev/null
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

// ObserveHostBoot performs one immediate VM runtime boot-ID and boundary observation.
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
inspection=$("${vm_binary}" --state-dir "${state_directory}" inspect "${machine}")
[ "$(printf '%%s\n' "${inspection}" | jq -r '.state')" = running ]
[ "$(printf '%%s\n' "${inspection}" | jq -r '.runtime.phase')" = running ]
boot_id=$(printf '%%s\n' "${inspection}" | jq -r '.runtime.boot_id // empty')
test -n "$boot_id"
printf "DANTE_HOST_BOOT_ID=%%s\n" "$boot_id"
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
	normalized, err := normalizeDPUNumberSlice(numbers)
	if err != nil {
		return "", err
	}
	values := make([]string, 0, len(normalized))
	for _, number := range normalized {
		values = append(values, strconv.Itoa(number))
	}
	return strings.Join(values, " "), nil
}

func normalizeDPUNumberSlice(numbers []int) ([]int, error) {
	if len(numbers) == 0 {
		numbers = []int{1, 2, 3}
	}
	seen := make(map[int]bool, len(numbers))
	values := make([]int, 0, len(numbers))
	for _, number := range numbers {
		if err := validateMachineNumber(number); err != nil {
			return nil, err
		}
		if seen[number] {
			continue
		}
		seen[number] = true
		values = append(values, number)
	}
	return values, nil
}

func validateMachineNumber(number int) error {
	if number < 1 || number > maxMachineCount {
		return fmt.Errorf("NICo local machine number must be between 1 and %d", maxMachineCount)
	}
	return nil
}
