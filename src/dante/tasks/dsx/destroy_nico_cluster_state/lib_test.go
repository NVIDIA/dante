// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_cluster_state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_cluster_state/types"
	"gotest.tools/v3/assert"
)

func TestDestroyNicoClusterStateRequiresConfirmationBeforeSSH(t *testing.T) {
	withClusterStateDryRun(t)
	task := Task{conf: types.Config{}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "confirm: true")
}

func TestDestroyNicoClusterStateDryRunUsesClient(t *testing.T) {
	recordFile := withClusterStateDryRun(t)
	confirmed := true
	task := Task{
		conf: types.Config{
			Confirm: &confirmed, WaitTimeoutSeconds: 600,
			SweepImage: "busybox:1.36", LocalPathDirectory: "/opt/local-path-provisioner",
		},
		workflowConf: tasks.WorkflowConfig{},
	}

	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.DestroyNicoClusterState != nil)
	assert.Assert(t, result.DestroyNicoClusterState.Removed)
	assert.Assert(t, result.DestroyNicoClusterState.Verified)
	assert.Assert(t, result.DestroyNicoClusterState.CertManagerPreserved)
	assert.Assert(t, result.DestroyNicoClusterState.PersistentDataRemoved)
	assert.Assert(t, result.DestroyNicoClusterState.LocalPathProvisionerRemoved)

	actions, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 1)
	assert.Assert(t, strings.Contains(string(actions), "DANTE_NICO_CLEAN_TIMEOUT"))
	assert.Assert(t, strings.Contains(string(actions), "DANTE_NICO_LOCAL_PATH_DIR"))
}

func withClusterStateDryRun(t *testing.T) string {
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
