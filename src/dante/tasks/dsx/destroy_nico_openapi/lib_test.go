// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_openapi

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_openapi/types"
	"gotest.tools/v3/assert"
)

func TestDestroyNicoOpenAPIRequiresConfirmation(t *testing.T) {
	task := Task{conf: types.Config{ContainerName: "dante-nico-openapi"}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "confirm: true")
}
