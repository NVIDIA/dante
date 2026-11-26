// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"testing"
)

// The lab's checksum helpers run on Ubuntu 22.04 hosts, whose Python 3.10
// lacks hashlib.file_digest. The Python tests remove it and run each helper.
func TestFileChecksumsWorkWithoutFileDigest(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for the checksum fallback tests")
	}
	command := exec.Command("python3", "dpf_test_assets/file_digest_fallback_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("checksum fallback tests: %v\n%s", err, output)
	}
}

// Host scripts must also avoid the other Python 3.11 APIs, such as tomllib
// without its tomli fallback. CI runs the same test on Ubuntu 22.04's Python.
func TestHostScriptsUsePython310APIs(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for the Python 3.10 compatibility tests")
	}
	command := exec.Command("python3", "dpf_test_assets/python310_compat_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Python 3.10 compatibility tests: %v\n%s", err, output)
	}
}
