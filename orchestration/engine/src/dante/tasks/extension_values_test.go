// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"reflect"
	"testing"
)

func TestOptionalTaskOverridesUseYAMLNamesWithoutBlueprintTypes(t *testing.T) {
	fixture := struct {
		Example *struct{ Value string } `yaml:"example-task"`
	}{Example: &struct{ Value string }{Value: "private-runtime-value"}}
	result := taskField(reflect.ValueOf(fixture), "example-task")
	if result != fixture.Example || taskString(result, "Value") != "private-runtime-value" {
		t.Fatal("optional runtime override was not preserved")
	}
	if taskField(reflect.ValueOf(fixture), "Example") != nil {
		t.Fatal("task lookup must use the public YAML name")
	}
	fixture.Example = nil
	if taskField(reflect.ValueOf(fixture), "example-task") != nil {
		t.Fatal("an unset task result must remain absent")
	}
}

func TestOptionalTaskOverridesHandleUnselectedTasksAndNonStringFields(t *testing.T) {
	if (WorkflowResults{}).TaskResult("unselected") != nil || (WorkflowConfig{}).TaskConfigString("unselected", "Value") != "" {
		t.Fatal("an unselected blueprint must not contribute an override")
	}
	for _, value := range []any{nil, 42, struct{ Value int }{42}} {
		if taskString(value, "Value") != "" {
			t.Fatal("a non-string value must not become a string override")
		}
	}
}
