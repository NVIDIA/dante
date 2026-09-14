// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"github.com/nvidia/dante/src/dante/pkg/configcompat"
	"gopkg.in/yaml.v3"
)

func (c *Config) UnmarshalYAML(value *yaml.Node) error {
	node, err := configcompat.NestKeys(value, "dpf", map[string]string{
		"dpf_enabled":          "enabled",
		"dpf_service_registry": "service_registry",
		"dpf_helm_repository":  "helm_repository",
		"dpf_image_tag":        "image_tag",
		"dpf_chart_version":    "chart_version",
		"dpf_bfb_url":          "bfb_url",
	})
	if err != nil {
		return err
	}
	type plain Config
	return node.Decode((*plain)(c))
}
