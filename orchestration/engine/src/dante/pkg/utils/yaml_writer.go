// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package utils provides utility functions for YAML manipulation and workflow configuration rendering.
package utils

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

func DumpYamlBytes(n interface{}) (rawContent []byte, err error) {
	return yaml.Marshal(n)
}

func RenderWorkflowConfig(config interface{}) (rawContent []byte, err error) {
	raw, err := yaml.Marshal(config)
	if err != nil {
		return nil, err
	}
	n := &yaml.Node{}
	err = yaml.Unmarshal(raw, n)
	if err != nil {
		return nil, err
	}
	n = n.Content[0]

	v := reflect.ValueOf(config)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	t := v.Type()
	n = addHeadComment(t, n)

	return DumpYamlBytes(n)
}

func addHeadComment(r reflect.Type, n *yaml.Node) *yaml.Node {
	// Mapping content alternates keys and values. Source line numbers are not
	// reliable field boundaries, particularly for flow mappings and omitted fields.
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		field, ok := findCorrectField(r, key.Value)
		if !ok {
			continue
		}
		key.HeadComment = WrapLine(field.Tag.Get("helptext"))
		if value.Kind == yaml.MappingNode {
			addHeadComment(field.Type, value)
		}
	}
	return n
}

func findCorrectField(r reflect.Type, fieldKey string) (reflect.StructField, bool) {
	for r.Kind() == reflect.Pointer {
		r = r.Elem()
	}
	switch r.Kind() {
	case reflect.Struct:
		for i := 0; i < r.NumField(); i++ {
			f := r.Field(i)
			y, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if y == "" {
				y = strings.ToLower(f.Name)
			}
			if y == fieldKey {
				return f, true
			}
		}
	case reflect.Map:
	default:
		panic(fmt.Sprintf("Not accounted-for mapping type: %v", r.Kind()))
	}
	return reflect.StructField{}, false
}
