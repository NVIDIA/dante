// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestStandardExec(t *testing.T) {
	cmd := Command("cat")
	cmd.execMode = "standard"

	in := uuid.NewString()
	cmd.Stdin = bytes.NewBuffer([]byte(in))
	out := bytes.NewBuffer(make([]byte, 0))
	cmd.Stdout = out

	err := cmd.Run()
	assert.NilError(t, err)

	assert.Equal(t, out.String(), in)
}

func TestConfigureExecCanDisableDryRunActionLog(t *testing.T) {
	disabled := false
	prevMode := DefaultExecMode
	prevFile := DefaultRecordFile
	t.Cleanup(func() {
		DefaultExecMode = prevMode
		DefaultRecordFile = prevFile
	})

	ConfigureExec(tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{
			ExecutionMode:          "dry-run",
			ExecutionFile:          filepath.Join(t.TempDir(), "dante-actions.jsonl"),
			DryRunActionLogEnabled: &disabled,
		},
	})

	assert.Equal(t, DefaultExecMode, "dry-run")
	assert.Equal(t, DefaultRecordFile, "")
}
