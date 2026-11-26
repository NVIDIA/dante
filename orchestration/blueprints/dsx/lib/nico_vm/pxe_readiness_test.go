// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"testing"
)

func TestDPFPXEReadinessBeforeNICoStartup(t *testing.T) {
	for _, program := range []string{"python3", "jq"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skipf("%s is required for PXE lifecycle tests", program)
		}
	}
	command := exec.Command("python3", "dpf_test_assets/pxe_readiness_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("PXE lifecycle tests: %v\n%s", err, output)
	}
}
