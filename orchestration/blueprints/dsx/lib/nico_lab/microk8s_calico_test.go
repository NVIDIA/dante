// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestMicrok8sCalicoReconciliation(t *testing.T) {
	cmd := exec.Command("python3", "-m", "unittest", "microk8s_calico_test")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestMicrok8sCalicoScriptSyntax(t *testing.T) {
	script := configureMicrok8sCalicoScript(120)
	assert.Assert(t, strings.Contains(script, "sudo_cmd python3"))
	assert.Assert(t, strings.HasSuffix(script, "120\n"))
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}
