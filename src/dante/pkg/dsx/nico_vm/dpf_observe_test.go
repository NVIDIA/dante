// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"testing"
)

func TestDPFObservationDryRunValidatesWithoutSSH(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, operation := range []func(string) error{(Client{}).ObserveDPF, (Client{}).VerifyDPFStack} {
		if err := operation("/home/test/vms"); err != nil {
			t.Fatal(err)
		}
		if err := operation("/"); err == nil {
			t.Fatal("unsafe runtime path accepted")
		}
	}
}
