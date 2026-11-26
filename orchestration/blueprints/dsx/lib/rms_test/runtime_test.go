// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestStageRuntimeExtractsEmbeddedFilesAndReusesDigestPath(t *testing.T) {
	req := validRequest(t.TempDir())
	req.RuntimeDir = filepath.Join(t.TempDir(), "runtime")

	firstPath, firstDigest, err := stageRuntime(req)
	assert.NilError(t, err)
	secondPath, secondDigest, err := stageRuntime(req)
	assert.NilError(t, err)

	assert.Equal(t, firstPath, secondPath)
	assert.Equal(t, firstDigest, secondDigest)
	assert.Equal(t, filepath.Base(firstPath), firstDigest)
	_, err = os.Stat(filepath.Join(firstPath, composeFileName))
	assert.NilError(t, err)
	compose, err := os.ReadFile(filepath.Join(firstPath, composeFileName))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(compose), "RMS_TEST_RACK_LABEL: ${RMS_TEST_RACK_LABEL"))
	deploymentConfiguration, err := os.ReadFile(filepath.Join(firstPath, runtimeDeployConfigPath))
	assert.NilError(t, err)
	assert.NilError(t, json.Unmarshal(deploymentConfiguration, &map[string]any{}))
	info, err := os.Stat(filepath.Join(firstPath, "scripts", "seed-selected-rack.sh"))
	assert.NilError(t, err)
	assert.Assert(t, info.Mode()&0o111 != 0)
}

func TestStageRuntimeRejectsModifiedStagedFiles(t *testing.T) {
	req := validRequest(t.TempDir())
	req.RuntimeDir = filepath.Join(t.TempDir(), "runtime")

	runtime, _, err := stageRuntime(req)
	assert.NilError(t, err)
	assert.NilError(t, os.WriteFile(filepath.Join(runtime, composeFileName), []byte("modified\n"), 0o644))

	_, _, err = stageRuntime(req)
	assert.ErrorContains(t, err, "contents do not match embedded runtime")
}
