// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_core/types"
	"gotest.tools/v3/assert"
)

func TestDeployNicoCoreDryRunIncludesReadinessGate(t *testing.T) {
	previousMode := exec.DefaultExecMode
	previousRecordFile := exec.DefaultRecordFile
	exec.DefaultExecMode = "dry-run"
	exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		exec.DefaultExecMode = previousMode
		exec.DefaultRecordFile = previousRecordFile
	})

	task := Task{
		conf:         types.Config{SourcePath: "/srv/nico"},
		workflowConf: tasks.WorkflowConfig{},
	}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.DeployNicoCore != nil)
	assert.Equal(t, result.DeployNicoCore.Release, "nico")
	assert.Equal(t, result.DeployNicoCore.Namespace, "nico-system")

	actions, err := os.ReadFile(exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 2)
}
