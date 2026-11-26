// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcache

import (
	"os"
	"os/exec"
	"testing"
)

func TestHelmCLIParsing(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 is required for chart cache integration tests")
	}
	if err := exec.Command(python, "-c", "import yaml").Run(); err != nil {
		t.Skip("PyYAML is required for chart cache integration tests")
	}
	cmd := exec.Command(python, "-m", "unittest", "discover", "-s", "assets", "-p", "test_chart*.py")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Helm CLI boundary regressions: %v\n%s", err, output)
	}
}
