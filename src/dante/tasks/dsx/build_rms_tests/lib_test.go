// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_rms_tests

import (
	"context"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_rms_tests/types"
	"gotest.tools/v3/assert"
)

type fakeBuilder struct {
	result rms_test.BuildResult
}

func (f fakeBuilder) Build(context.Context, rms_test.Request) (rms_test.BuildResult, error) {
	return f.result, nil
}

func TestRunStoresBuildResult(t *testing.T) {
	task := Task{
		conf: types.Config{},
		client: fakeBuilder{result: rms_test.BuildResult{
			Executed:        true,
			Built:           true,
			RuntimeManifest: "/reports/runtime.json",
			BuildLog:        "/reports/build.log",
		}},
	}

	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, results.BuildRmsTests != nil)
	assert.Assert(t, results.BuildRmsTests.Built)
	assert.Equal(t, results.BuildRmsTests.RuntimeManifest, "/reports/runtime.json")
}
