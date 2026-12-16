// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import "gopkg.in/yaml.v3"

// LegacyConfig reads former keys only at the configuration boundary.
// global.dsx_workshop takes precedence over global.workshop and the nested legacy key.
func LegacyConfig(literal string) (*Config, error) {
	var document struct {
		Global struct {
			DSXWorkshop *Config `yaml:"dsx_workshop"`
			Workshop    *Config `yaml:"workshop"`
			Visualizer  struct {
				Workshop *Config `yaml:"workshop"`
			} `yaml:"visualizer"`
		} `yaml:"global"`
	}
	if err := yaml.Unmarshal([]byte(literal), &document); err != nil {
		return nil, err
	}
	if document.Global.DSXWorkshop != nil {
		return nil, nil
	}
	if document.Global.Workshop != nil {
		return document.Global.Workshop, nil
	}
	legacy := document.Global.Visualizer.Workshop
	if legacy != nil && legacy.Enabled == nil {
		enabled := true
		legacy.Enabled = &enabled
	}
	return legacy, nil
}
