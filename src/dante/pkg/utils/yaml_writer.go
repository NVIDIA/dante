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
	// Only take the first element on each line
	// This is the key that line - the rest are just values
	lastLine := -1
	lastKey := ""
	for _, c := range n.Content {
		if c.Line <= lastLine {
			continue
		}
		lastLine = c.Line

		switch c.Kind {
		case yaml.MappingNode:
			nr, ok := findCorrectField(r, lastKey)
			if !ok {
				continue
			}
			addHeadComment(nr.Type, c)
		case yaml.SequenceNode:
			// sequence nodes are for lists
			fallthrough
		case yaml.ScalarNode:
			nr, ok := findCorrectField(r, c.Value)
			if !ok {
				continue
			}
			ht := nr.Tag.Get("helptext")
			c.HeadComment = WrapLine(ht)
			lastKey = c.Value
		case yaml.DocumentNode:
			fallthrough
		case yaml.AliasNode:
			continue
		default:
			// Node kind not understood - support may be required
			// Note: cannot log here due to import cycle with log package
		}
	}
	return n
}

func findCorrectField(r reflect.Type, fieldKey string) (reflect.StructField, bool) {
	switch r.Kind() {
	case reflect.Struct:
		for i := 0; i < r.NumField(); i++ {
			f := r.Field(i)
			y := f.Tag.Get("yaml")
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
