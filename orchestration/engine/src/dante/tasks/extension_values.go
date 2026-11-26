// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"reflect"
	"strings"
)

// TaskResult returns an optional registered task's result by its YAML name.
// Missing tasks and nil result pointers return nil.
func (r WorkflowResults) TaskResult(name string) any {
	return taskField(reflect.ValueOf(r), name)
}

// TaskResultString reads an optional string override without coupling shared
// clients to a blueprint's generated result type. Unset overrides return empty.
func (r WorkflowResults) TaskResultString(name, field string) string {
	return taskString(r.TaskResult(name), field)
}

// TaskResultValue reads an optional result field without importing its task type.
// Missing tasks, unset results and unknown fields return nil.
func (r WorkflowResults) TaskResultValue(name, field string) any {
	value := reflect.ValueOf(r.TaskResult(name))
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if !value.IsValid() || value.Kind() != reflect.Struct {
		return nil
	}
	selected := value.FieldByName(field)
	if !selected.IsValid() || !selected.CanInterface() {
		return nil
	}
	return selected.Interface()
}

// TaskConfigString reads an optional task setting through the common contract.
func (c WorkflowConfig) TaskConfigString(name, field string) string {
	return taskString(taskField(reflect.ValueOf(c.Tasks), name), field)
}

func taskField(value reflect.Value, name string) any {
	for i := 0; i < value.NumField(); i++ {
		if strings.Split(value.Type().Field(i).Tag.Get("yaml"), ",")[0] != name {
			continue
		}
		field := value.Field(i)
		if (field.Kind() == reflect.Pointer || field.Kind() == reflect.Interface) && field.IsNil() {
			return nil
		}
		return field.Interface()
	}
	return nil
}

func taskString(value any, field string) string {
	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Pointer || reflected.Kind() == reflect.Interface) {
		if reflected.IsNil() {
			return ""
		}
		reflected = reflected.Elem()
	}
	if !reflected.IsValid() || reflected.Kind() != reflect.Struct {
		return ""
	}
	selected := reflected.FieldByName(field)
	if !selected.IsValid() || selected.Kind() != reflect.String {
		return ""
	}
	return selected.String()
}
