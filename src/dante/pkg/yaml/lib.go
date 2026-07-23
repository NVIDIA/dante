// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package yaml

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// WriteYAMLFile marshals a value and writes it to disk with 0644 permissions.
func WriteYAMLFile(path string, value interface{}) error {
	return WriteYAMLFileWithPerm(path, value, 0644)
}

// WriteYaml is a compatibility alias for WriteYAMLFile.
func WriteYaml(path string, value interface{}) error {
	return WriteYAMLFile(path, value)
}

// WriteYAMLFileWithPerm marshals a value and writes it to disk using the provided permissions.
func WriteYAMLFileWithPerm(path string, value interface{}, perm os.FileMode) error {
	content, err := yaml.Marshal(value)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}

	if err := os.WriteFile(path, content, perm); err != nil {
		return err
	}

	_ = dante_exec.RecordActionEvent("yaml WriteYAMLFile", map[string]interface{}{
		"path":    path,
		"content": string(content),
	})
	return nil
}
