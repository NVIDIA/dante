// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package register_nico_simulator_site

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/register_nico_simulator_site/types"
	"gotest.tools/v3/assert"
	"testing"
)

func TestDryRunDoesNotClaimPairedSite(t *testing.T) {
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	task := Task{conf: types.Config{SiteName: "stratum-ds9", DeploymentID: "ds9", APIBaseURL: "http://unreachable.invalid", APITokenURL: "http://unreachable.invalid/token", APIClientID: "demo", APIClientSecret: "test", Organization: "test-org", TimeoutSeconds: 120}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.RegisterNicoSimulatorSite.Planned)
	assert.Equal(t, result.RegisterNicoSimulatorSite.Status, "Pending")
}
