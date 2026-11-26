// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package populate_mock_aifactory_data

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/populate_mock_aifactory_data/types"
	"gotest.tools/v3/assert"
)

func TestPopulateMockAIFactoryDataDryRun(t *testing.T) {
	previousMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previousMode })
	confirmed := true
	requireAll := true
	task := Task{
		workflowConf: tasks.WorkflowConfig{},
		conf: types.Config{
			Confirm: &confirmed, RequireAllDatabases: &requireAll, Scenario: "large-ai-factory", Organization: "test-org", Seed: 42,
			Sites: 2, Tenants: 10, RacksPerSite: 8, ComputeTraysPerRack: 18,
			SwitchesPerRack: 2, PowerShelvesPerRack: 4, VPCsPerTenantPerSite: 2,
			SubnetsPerVPC:             4,
			MachineUtilizationPercent: 75, HistoricalTasks: 250,
		},
	}

	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.PopulateMockAifactoryData != nil)
	assert.Equal(t, len(result.PopulateMockAifactoryData.Databases), 5)
	assert.Equal(t, result.PopulateMockAifactoryData.Machines, 288)
	assert.Equal(t, result.PopulateMockAifactoryData.Instances, 216)
	assert.Equal(t, result.PopulateMockAifactoryData.Organization, "test-org")
}
