// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

import (
	"github.com/nvidia/dante/src/dante/pkg/configcompat"
	"gopkg.in/yaml.v3"
)

func (c *Config) UnmarshalYAML(value *yaml.Node) error {
	node, err := configcompat.NestKeys(value, "dpf", map[string]string{
		"dpf_enabled":       "enabled",
		"dpf_chart_version": "chart_version",
		"dpf_build_version": "build_version",
	})
	if err != nil {
		return err
	}
	type plain Config
	return node.Decode((*plain)(c))
}
