// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_openapi

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"

	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_openapi/types"
	"gotest.tools/v3/assert"
)

func TestDestroyNicoOpenAPIRequiresConfirmation(t *testing.T) {
	task := stage{conf: types.Config{ContainerName: "dante-nico-openapi"}}
	err := task.run(&stages.Results{})
	assert.ErrorContains(t, err, "confirm: true")
}
