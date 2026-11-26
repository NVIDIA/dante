// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestEmptyYamlProducesConfigWithNoNils(t *testing.T) {
	cfg, err := LoadWorkflowConfigFromLiteral("{}")
	assert.NilError(t, err)

	nilPaths := collectNilPaths(reflect.ValueOf(cfg), "config", map[uintptr]struct{}{})
	if len(nilPaths) > 0 {
		t.Fatalf(
			"empty yaml produced config containing nil values (%d):\n%s",
			len(nilPaths),
			strings.Join(nilPaths, "\n"),
		)
	}
}

func collectNilPaths(v reflect.Value, path string, visited map[uintptr]struct{}) []string {
	if !v.IsValid() {
		return nil
	}

	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return []string{path}
		}
		return collectNilPaths(v.Elem(), path, visited)
	case reflect.Pointer:
		if v.IsNil() {
			return []string{path}
		}
		ptr := v.Pointer()
		if _, ok := visited[ptr]; ok {
			return nil
		}
		visited[ptr] = struct{}{}
		return collectNilPaths(v.Elem(), path, visited)
	case reflect.Map:
		if v.IsNil() {
			return []string{path}
		}
		nilPaths := []string{}
		iter := v.MapRange()
		for iter.Next() {
			keyPath := fmt.Sprintf("%s[%v]", path, iter.Key().Interface())
			nilPaths = append(nilPaths, collectNilPaths(iter.Value(), keyPath, visited)...)
		}
		return nilPaths
	case reflect.Slice:
		if v.IsNil() {
			return []string{path}
		}
		nilPaths := []string{}
		for i := range v.Len() {
			nilPaths = append(nilPaths, collectNilPaths(v.Index(i), fmt.Sprintf("%s[%d]", path, i), visited)...)
		}
		return nilPaths
	case reflect.Struct:
		nilPaths := []string{}
		t := v.Type()
		for i := range v.NumField() {
			field := t.Field(i)
			// Skip unexported fields.
			if field.PkgPath != "" {
				continue
			}
			fieldPath := path + "." + field.Name
			nilPaths = append(nilPaths, collectNilPaths(v.Field(i), fieldPath, visited)...)
		}
		return nilPaths
	case reflect.Array:
		nilPaths := []string{}
		for i := range v.Len() {
			nilPaths = append(nilPaths, collectNilPaths(v.Index(i), fmt.Sprintf("%s[%d]", path, i), visited)...)
		}
		return nilPaths
	default:
		return nil
	}
}
