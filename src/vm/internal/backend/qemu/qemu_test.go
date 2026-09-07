// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"testing"

	"github.com/nvidia/dante/src/vm/internal/backend"
	"github.com/nvidia/dante/src/vm/internal/domain"
)

func TestStartRequestUsesPendingNetworkBoot(t *testing.T) {
	machine := domain.Machine{BootOnceNetwork: true}
	if startRequest(machine, domain.NetworkAttachment{}, backend.StartOptions{}).BootOnceNetwork {
		t.Fatal("a consumed image default must not re-arm network boot")
	}
	machine.PendingBootOnceNetwork = true
	if !startRequest(machine, domain.NetworkAttachment{}, backend.StartOptions{}).BootOnceNetwork {
		t.Fatal("a pending network boot must be passed to QEMU")
	}
}
