// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"testing"
)

func TestExistingRuntimeDryRunDoesNotRequireSSH(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	result, err := (Client{}).ConfigureExistingRuntime(InstallRequest{WorkingDirectory: "/var/tmp/dante-vm-test"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready || result.VMBinarySource != "existing" || result.VMBinaryPath != "/var/tmp/dante-vm-test/bin/vm" {
		t.Fatalf("unexpected result: %+v", result)
	}
}
