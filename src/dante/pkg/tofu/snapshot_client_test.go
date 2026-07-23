// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tofu

import (
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestNewClientDryRunUsesSnapshotOutput(t *testing.T) {
	prevMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = prevMode
	})

	c, err := NewClient(Config{
		BinaryPath: "terraform",
		OutputDir:  "iac",
	})
	assert.NilError(t, err)

	out, err := c.Output(OutputRequest{Module: "ignored"})
	assert.NilError(t, err)
	assert.Equal(t, string(out), "{}")
}
