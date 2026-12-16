// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package register_nico_simulator_site

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/register_nico_simulator_site/types"
	"gotest.tools/v3/assert"
)

func TestDryRunDoesNotClaimPairedSite(t *testing.T) {
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	task := stage{conf: types.Config{SiteName: "stratum-demo", DeploymentID: "demo", APIBaseURL: "http://unreachable.invalid", APITokenURL: "http://unreachable.invalid/token", APIClientID: "demo", APIClientSecret: "test", Organization: "test-org", TimeoutSeconds: 120}}
	result := &stages.Results{}
	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.RegisterNicoSimulatorSite.Planned)
	assert.Equal(t, result.RegisterNicoSimulatorSite.Status, "Pending")
}
