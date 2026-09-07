// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"testing"
	"time"

	"github.com/nvidia/dante/src/vm/internal/machinespec"
)

func TestMachineFromResolvedSpecArmsInitialNetworkBoot(t *testing.T) {
	machine := machineFromResolvedSpec(machinespec.ResolvedMachineSpec{BootOnceNetwork: true}, time.Time{})
	if !machine.BootOnceNetwork || !machine.PendingBootOnceNetwork {
		t.Fatal("a boot-once image must arm the machine's initial network boot")
	}
}
