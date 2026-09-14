// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	"github.com/nvidia/dante/src/dante/pkg/configcompat"
	"gopkg.in/yaml.v3"
)

func (c *Config) UnmarshalYAML(value *yaml.Node) error {
	node, err := configcompat.NestKeys(value, "dpf", map[string]string{
		"dpf_enabled":         "enabled",
		"dpf_dpu_interface":   "dpu_interface",
		"dpf_dpu_cluster_vip": "dpu_cluster_vip",
	})
	if err != nil {
		return err
	}
	type plain Config
	return node.Decode((*plain)(c))
}
