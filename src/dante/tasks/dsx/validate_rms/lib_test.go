// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_rms

import (
	"context"
	"errors"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_rms/types"
	"gotest.tools/v3/assert"
)

type recordingClient struct {
	requests []rms_test.Request
	result   rms_test.Result
	err      error
}

func (c *recordingClient) Run(_ context.Context, request rms_test.Request) (rms_test.Result, error) {
	c.requests = append(c.requests, request)
	return c.result, c.err
}

func mappedResult() rms_test.Result {
	return rms_test.Result{
		Executed:               true,
		Passed:                 true,
		TotalTestGroups:        2,
		TotalProcedureSections: 12,
		TotalTestSteps:         12,
		PassedTests:            12,
		TestGroups: []rms_test.TestGroupResult{
			{
				ID:             "rack-state-reset",
				Status:         rms_test.StepStatusPassed,
				TotalTestSteps: 1,
				PassedTests:    1,
			},
			{
				ID:             "stateless-power-control",
				Status:         rms_test.StepStatusPassed,
				TotalTestSteps: 11,
				PassedTests:    11,
			},
		},
		RuntimeSHA256:   "runtime-hash",
		RMSRevision:     "rms-sha",
		ProcedurePath:   "procedure.json",
		ProcedureSHA256: "procedure-hash",
		ConfigPath:      "rack.yaml",
		ConfigSHA256:    "config-hash",
		ComposeLog:      "/reports/test.log",
		DiagnosticsLog:  "/reports/diagnostics.log",
	}
}

func TestExecuteRunsCompleteProcedureOnce(t *testing.T) {
	client := &recordingClient{result: mappedResult()}
	task := Task{conf: types.Config{}, client: client}

	result, err := task.Execute()
	assert.NilError(t, err)
	assert.Equal(t, len(client.requests), 1)
	assert.Equal(t, client.requests[0].TestGroup, "")
	assert.Assert(t, result.Passed)
	assert.Equal(t, result.TotalTestGroups, 2)
	assert.Equal(t, result.TotalProcedureSections, 12)
	assert.Equal(t, result.TotalTestSteps, 12)
	assert.Equal(t, result.PassedTests, 12)
	assert.Equal(t, len(result.TestGroups), 2)
	assert.Equal(t, result.TestGroups[0].ID, "rack-state-reset")
	assert.Equal(t, result.ComposeLog, "/reports/test.log")
	assert.Equal(t, result.DiagnosticsLog, "/reports/diagnostics.log")
}

func TestExecuteRunsOnlyConfiguredGroup(t *testing.T) {
	result := mappedResult()
	result.TestGroup = "compute-firmware-updates"
	result.TotalTestGroups = 1
	result.TotalProcedureSections = 5
	result.TotalTestSteps = 5
	result.PassedTests = 5
	result.TestGroups = []rms_test.TestGroupResult{{
		ID:             "compute-firmware-updates",
		Status:         rms_test.StepStatusPassed,
		TotalTestSteps: 5,
		PassedTests:    5,
	}}
	client := &recordingClient{result: result}
	task := Task{
		conf:   types.Config{TestGroup: "compute-firmware-updates"},
		client: client,
	}

	mapped, err := task.Execute()
	assert.NilError(t, err)
	assert.Equal(t, len(client.requests), 1)
	assert.Equal(t, client.requests[0].TestGroup, "compute-firmware-updates")
	assert.Equal(t, mapped.TestGroup, "compute-firmware-updates")
}

func TestExecuteRetainsEvidenceOnFailure(t *testing.T) {
	result := mappedResult()
	result.Passed = false
	result.PassedTests = 11
	result.FailedTests = 1
	result.TestGroups[1].Status = rms_test.StepStatusFailed
	result.TestGroups[1].PassedTests = 10
	result.TestGroups[1].FailedTests = 1
	client := &recordingClient{
		result: result,
		err:    errors.New("RMS tests failed"),
	}
	task := Task{conf: types.Config{}, client: client}

	mapped, err := task.Execute()
	assert.ErrorContains(t, err, "RMS tests failed")
	assert.Assert(t, !mapped.Passed)
	assert.Equal(t, mapped.FailedTests, 1)
	assert.Equal(t, mapped.ComposeLog, "/reports/test.log")
	assert.Equal(t, mapped.DiagnosticsLog, "/reports/diagnostics.log")
}

func TestMapResultPreservesMicroK8sImages(t *testing.T) {
	mapped := mapResult(rms_test.Result{
		DeviceRevision: "device-sha",
		RMSImage:       "rms-digest",
		DeviceImage:    "device-digest",
		RunnerImage:    "runner-digest",
	})
	assert.Equal(t, mapped.DeviceRevision, "device-sha")
	assert.Equal(t, mapped.RMSImage, "rms-digest")
	assert.Equal(t, mapped.DeviceImage, "device-digest")
	assert.Equal(t, mapped.RunnerImage, "runner-digest")
}
