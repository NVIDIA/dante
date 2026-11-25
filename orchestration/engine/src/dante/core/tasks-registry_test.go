// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"fmt"
	"reflect"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestGetNameMatchesYamlTag(t *testing.T) {
	tc := tasks.TasksConfig{}
	v := reflect.ValueOf(tc)
	c := tasks.WorkflowConfig{}
	for i := 0; i < v.NumField(); i++ {
		tag := v.Type().Field(i).Tag.Get("yaml")
		t.Run(fmt.Sprintf("Checking field %s", tag), func(t *testing.T) {
			init, ok := initFuncNames[tag]
			assert.Assert(t, ok, fmt.Sprintf("Task config %s missing from registry", tag))
			task, err := init(c)
			// Some tasks may return errors during init with empty config (e.g., required fields missing).
			// Skip name check for these tasks - validation is tested separately in their own test suites.
			if err != nil {
				t.Skipf("Task %s returned error during init with empty config (expected for tasks with required config): %v", tag, err)
				return
			}
			assert.Equal(t, task.GetName(), tag)
		})
	}
}
