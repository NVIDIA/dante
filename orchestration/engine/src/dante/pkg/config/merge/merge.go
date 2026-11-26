// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package merge

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nvidia/dante/src/dante/pkg/utils"
)

type mergeUpdate struct {
	Path  string
	Value string
}

func applyMergeUpdates(doc map[string]any, updates []mergeUpdate) {
	for _, upd := range updates {
		if upd.Path == "" {
			continue
		}
		setPathValue(doc, upd.Path, upd.Value)
	}
}

func splitPath(path string) []string {
	raw := strings.Split(path, ".")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func setPathValue(root map[string]any, path string, value string) {
	parts := splitPath(path)
	if len(parts) == 0 {
		return
	}

	current := root
	for i := 0; i < len(parts)-1; i++ {
		key := parts[i]
		next, ok := current[key]
		if !ok {
			child := map[string]any{}
			current[key] = child
			current = child
			continue
		}

		nextMap, ok := next.(map[string]any)
		if !ok {
			// Overwrite incompatible non-map values while traversing.
			child := map[string]any{}
			current[key] = child
			current = child
			continue
		}
		current = nextMap
	}

	current[parts[len(parts)-1]] = value
}

func collectTaggedMergeUpdates(input any, tagName string) []mergeUpdate {
	updates := make([]mergeUpdate, 0)
	collectTaggedMergeUpdatesValue(reflect.ValueOf(input), tagName, &updates)
	return updates
}

func collectTaggedMergeUpdatesValue(v reflect.Value, tagName string, updates *[]mergeUpdate) {
	if !v.IsValid() {
		return
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}

	if v.Kind() != reflect.Struct {
		return
	}

	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		fv := v.Field(i)

		if !fv.CanInterface() {
			continue
		}

		destTag := sf.Tag.Get(tagName)
		if destTag != "" {
			if fv.Kind() == reflect.String {
				val := strings.TrimSpace(fv.String())
				if val != "" {
					dests := strings.Split(destTag, ";")
					for _, dest := range dests {
						dest = strings.TrimSpace(dest)
						if dest == "" {
							continue
						}
						*updates = append(*updates, mergeUpdate{Path: dest, Value: val})
					}
				}
			}
			continue
		}

		collectTaggedMergeUpdatesValue(fv, tagName, updates)
	}
}

func runMerge(
	danteYAMLPath string,
	inputPath string,
	input any,
	tagName string,
	dryRun bool,
	output io.Writer,
) error {
	inputRaw, err := os.ReadFile(inputPath)
	if err != nil {
		return fmt.Errorf("failed to read merge input file %s: %w", inputPath, err)
	}
	if err := utils.LoadYamlBytes(input, inputRaw); err != nil {
		return fmt.Errorf("failed to parse merge input yaml %s: %w", inputPath, err)
	}

	updates := collectTaggedMergeUpdates(input, tagName)

	existingRaw, err := os.ReadFile(danteYAMLPath)
	if err != nil {
		return fmt.Errorf("failed to read dante workflow file %s: %w", danteYAMLPath, err)
	}
	doc := map[string]any{}
	if err := utils.LoadYamlBytes(&doc, existingRaw); err != nil {
		return fmt.Errorf("failed to parse dante workflow yaml %s: %w", danteYAMLPath, err)
	}

	applyMergeUpdates(doc, updates)
	outRaw, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("failed to render merged dante workflow yaml: %w", err)
	}

	if dryRun {
		if output == nil {
			output = os.Stdout
		}
		if _, err := output.Write(outRaw); err != nil {
			return fmt.Errorf("failed to write dry-run output: %w", err)
		}
		return nil
	}

	if err := os.WriteFile(danteYAMLPath, outRaw, 0o644); err != nil {
		return fmt.Errorf("failed to write merged workflow yaml %s: %w", danteYAMLPath, err)
	}
	return nil
}
