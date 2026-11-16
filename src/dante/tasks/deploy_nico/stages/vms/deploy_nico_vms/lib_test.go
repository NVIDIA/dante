// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_nico_vms

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"testing"
)

func TestManagedHostResultsPreservesDPUCredentialIdentity(t *testing.T) {
	hosts := managedHostResults([]nico_vm.ManagedHostTopology{{
		Number:           1,
		HostName:         "nico-local-host-1",
		BMCMACAddress:    "02:00:00:01:00:04",
		DPUBMCMACAddress: "02:00:00:01:00:01",
	}})
	if len(hosts) != 1 || hosts[0].DPUBMCMACAddress != "02:00:00:01:00:01" {
		t.Fatalf("DPU identity and onboarding mode were not preserved in deployment output: %#v", hosts)
	}
}
