// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"testing"

	"github.com/google/uuid"
	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestValidateEnvironment(t *testing.T) {
	type tc struct {
		env   tasks.Environment
		name  string
		valid bool
	}
	cases := []tc{
		{
			name:  "Valid",
			env:   tasks.EnvironmentAKS,
			valid: true,
		},
		{
			name:  "Noop",
			env:   tasks.EnvironmentNoop,
			valid: true,
		},
		{
			name:  "Empty",
			env:   tasks.Environment(""),
			valid: false,
		},
		{
			name:  "Random",
			env:   tasks.Environment(uuid.NewString()),
			valid: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			valid := ValidateSettings(tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Environment: c.env,
				},
			})
			assert.Assert(t, valid == c.valid)
		})
	}
}
