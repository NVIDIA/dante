// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

func LoadYamlBytes(config interface{}, rawContent []byte) error {
	if err := yaml.Unmarshal(rawContent, config); err != nil {
		return fmt.Errorf("utils::LoadYamlFile failed to unmarshal yaml: %w", err)
	}
	return nil
}
