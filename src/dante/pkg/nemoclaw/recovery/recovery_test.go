// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recovery

import (
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
	"os/exec"
	"testing"
	"time"
)

func TestRecoveryServiceOwnershipAndFailure(t *testing.T) {
	cmd := exec.Command("python3", "-m", "unittest", "test_recovery.py")
	output, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(output))
}

func TestRebootDryRunDoesNotConnectOrWait(t *testing.T) {
	old := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	defer func() { dante_exec.DefaultExecMode = old }()
	assert.NilError(t, RebootAndVerify(nil, "", "alpha", time.Hour))
}
