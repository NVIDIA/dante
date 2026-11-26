// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
	"os"
	"path/filepath"
	"testing"
)

func createConfig(t *testing.T, c string) tasks.WorkflowConfig {
	tmp, err := os.MkdirTemp("/tmp", "dante-*")
	assert.NilError(t, err)

	fp := filepath.Join(tmp, "test.yaml")
	err = os.WriteFile(fp, []byte(c), 0400)
	assert.NilError(t, err)

	conf, err := LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}

func createInvalidConfig(t *testing.T, c string) error {
	tmp := t.TempDir()
	fp := filepath.Join(tmp, "test.yaml")
	err := os.WriteFile(fp, []byte(c), 0400)
	assert.NilError(t, err)

	_, err = LoadWorkflowConfig(fp)
	return err
}
