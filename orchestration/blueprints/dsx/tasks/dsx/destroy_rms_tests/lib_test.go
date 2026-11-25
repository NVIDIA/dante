// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms_tests

import (
	"context"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_rms_tests/types"
	"gotest.tools/v3/assert"
)

type fakeDestroyer struct {
	request rms_test.Request
}

func (f *fakeDestroyer) Destroy(_ context.Context, req rms_test.Request) (rms_test.DestroyResult, error) {
	f.request = req
	return rms_test.DestroyResult{Executed: true, Destroyed: true}, nil
}

func TestRunUsesOnlyItsOwnConfiguration(t *testing.T) {
	client := &fakeDestroyer{}
	task := Task{conf: types.Config{OutputDir: "/reports"}, client: client}
	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, client.request.OutputDir, "/reports")
	assert.Equal(t, client.request.RuntimeManifestPath, "")
	assert.Assert(t, results.DestroyRmsTests != nil)
	assert.Assert(t, results.DestroyRmsTests.Destroyed)
}
