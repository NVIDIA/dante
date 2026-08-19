// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_machine_a_tron

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_machine_a_tron/types"
	"gotest.tools/v3/assert"
)

func TestDestroyNicoMachineATronRequiresConfirmation(t *testing.T) {
	withDryRun(t)
	task := Task{conf: types.Config{SourcePath: "/srv/nico"}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "confirm: true")
	assert.ErrorContains(t, err, "simulation-only")
}

func TestDestroyNicoMachineATronDryRun(t *testing.T) {
	recordFile := withDryRun(t)
	confirmed := true
	deleteNamespace := true
	task := Task{
		conf: types.Config{
			Confirm: &confirmed, SourcePath: "/srv/nico", DeleteNamespace: &deleteNamespace,
		},
		workflowConf: tasks.WorkflowConfig{},
	}

	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.DestroyNicoMachineATron != nil)
	assert.Equal(t, result.DestroyNicoMachineATron.SourcePath, "/srv/nico")
	assert.Equal(t, result.DestroyNicoMachineATron.Release, "nico-machine-a-tron")
	assert.Equal(t, result.DestroyNicoMachineATron.Namespace, "nico-mat")
	assert.Assert(t, result.DestroyNicoMachineATron.Removed)
	assert.Assert(t, result.DestroyNicoMachineATron.NamespaceRemoved)

	actions, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 1)
	assert.Assert(t, strings.Contains(string(actions), "MAT_NAMESPACE"))
}

func withDryRun(t *testing.T) string {
	t.Helper()
	previousMode := exec.DefaultExecMode
	previousRecordFile := exec.DefaultRecordFile
	exec.DefaultExecMode = "dry-run"
	exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		exec.DefaultExecMode = previousMode
		exec.DefaultRecordFile = previousRecordFile
	})
	return exec.DefaultRecordFile
}
