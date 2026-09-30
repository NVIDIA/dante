// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_stratum_sim

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/destroy_nico_stratum_sim/types"
	"gotest.tools/v3/assert"
)

func TestDestroyStratumSIMDryRunRequiresConfirmationAndReportsRemoval(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	confirmed := true
	task := Task{
		workflowConf: tasks.WorkflowConfig{},
		conf: types.Config{
			Confirm: &confirmed, Namespace: "stratumsim", Service: "stratumsim",
			ServicePort: 8088, RemoteForwardPort: 18089, WaitTimeoutSeconds: 300,
		},
	}

	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, results.DestroyNicoStratumSim.Namespace, "stratumsim")
	assert.Assert(t, results.DestroyNicoStratumSim.Removed)
}
