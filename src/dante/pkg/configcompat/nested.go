// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configcompat

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// NestKeys migrates explicitly named legacy YAML keys into a nested mapping.
// It preserves the input node and rejects two spellings of the same option,
// including an explicit false paired with a legacy true.
func NestKeys(input *yaml.Node, name string, aliases map[string]string) (*yaml.Node, error) {
	if input.Kind != yaml.MappingNode {
		return input, nil
	}
	output := *input
	output.Content = nil
	var nested *yaml.Node
	for i := 0; i < len(input.Content); i += 2 {
		key, value := input.Content[i], input.Content[i+1]
		if key.Value == name {
			if nested != nil {
				return nil, fmt.Errorf("duplicate configuration node %s", name)
			}
			if value.Kind == yaml.AliasNode {
				value = value.Alias
			}
			if value.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("%s must be a mapping", name)
			}
			copy := *value
			copy.Content = append([]*yaml.Node(nil), value.Content...)
			nested = &copy
			output.Content = append(output.Content, key, nested)
		} else if _, legacy := aliases[key.Value]; !legacy {
			output.Content = append(output.Content, key, value)
		}
	}
	for i := 0; i < len(input.Content); i += 2 {
		key, value := input.Content[i], input.Content[i+1]
		newName, legacy := aliases[key.Value]
		if !legacy {
			continue
		}
		if nested == nil {
			nested = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			output.Content = append(output.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, nested)
		}
		for j := 0; j < len(nested.Content); j += 2 {
			if nested.Content[j].Value == newName {
				return nil, fmt.Errorf("configure %s.%s only once; remove the legacy %s key", name, newName, key.Value)
			}
		}
		nested.Content = append(nested.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: newName}, value)
	}
	return &output, nil
}
