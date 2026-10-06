// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os"
	"os/exec"
	"testing"
)

func TestDPFRuntimeImageRecipe(t *testing.T) {
	command := exec.Command("python3", "-m", "unittest", "discover", "-s", "assets", "-p", "dpf_runtime_image_test.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("DPF runtime image recipe regression tests: %v\n%s", err, output)
	}
}
