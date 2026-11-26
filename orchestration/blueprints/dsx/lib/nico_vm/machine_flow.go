// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
)

const (
	defaultMachineCount = 3
	maxMachineCount     = 99
)

// DefaultManagedHostTopology returns the default three-host topology.
func DefaultManagedHostTopology() []ManagedHostTopology {
	return managedHostTopology()
}

// ManagedHostTopologyForCount returns deterministic identities for a scalable
// nico-local VM stack. The leading forceInject entries use direct registration.
func managedHostTopology() []ManagedHostTopology {
	result := make([]ManagedHostTopology, 0, defaultMachineCount)
	for number := 1; number <= defaultMachineCount; number++ {
		result = append(result, ManagedHostTopology{
			Number: number, HostName: fmt.Sprintf("nico-local-dpf-host-%d", number),
			DPUName: fmt.Sprintf("nico-local-dpf-dpu-%d", number), HostBMCName: fmt.Sprintf("nico-local-dpf-host-bmc-%d", number),
			BMCMACAddress: fmt.Sprintf("02:00:00:%02x:00:04", number), DPUBMCMACAddress: fmt.Sprintf("02:00:00:%02x:00:01", number),
			DPUFactoryMACAddress: fmt.Sprintf("02:00:00:%02x:00:02", number),
			ChassisSerial:        fmt.Sprintf("020000%02d0004", number), DPUSerial: fmt.Sprintf("MT020000%02d0003", number),
		})
	}
	return result
}

// RearmDPUs performs the one state-changing VM phase needed to put selected
// blank DPU disks into the NICo PXE flow. It contains no polling sleeps.

// RearmHosts prepares selected hosts after DPU enrollment so their one-shot
// firmware PXE attempt reaches NICo, preserving controller-owned power cycles.

// WaitForDPUDiscovery waits only for the selected DPUs to obtain the
// Machine-interface IDs required by Forge's direct discovery call.

// ObserveDPUAgent performs one immediate readiness observation without sleeping.

// ObserveHostBoot performs one immediate VM runtime boot-ID and boundary observation.
// previousBootID is used only to make dry-run convergence explicit.
