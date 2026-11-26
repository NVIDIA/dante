// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms_tests

import (
	"context"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms_tests/types"
	"gotest.tools/v3/assert"
)

type fakeDeployer struct {
	request rms_test.Request
}

func (f *fakeDeployer) Deploy(_ context.Context, req rms_test.Request) (rms_test.DeployResult, error) {
	f.request = req
	return rms_test.DeployResult{Executed: true, Deployed: true, RuntimeManifest: req.RuntimeManifestPath}, nil
}

func TestRunUsesOnlyItsOwnConfiguration(t *testing.T) {
	client := &fakeDeployer{}
	task := Task{conf: types.Config{OutputDir: "/reports"}, client: client}
	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, client.request.OutputDir, "/reports")
	assert.Equal(t, client.request.RuntimeManifestPath, "")
	assert.Assert(t, results.DeployRmsTests != nil)
	assert.Assert(t, results.DeployRmsTests.Deployed)
}
