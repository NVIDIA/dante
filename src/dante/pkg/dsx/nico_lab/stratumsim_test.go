// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"gotest.tools/v3/assert"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStratumSIMProxyDoesNotChangeLegacyLab(t *testing.T) {
	req := LabConfigRequest{}
	legacy := buildPrepareLabConfigScript(req, "/source", "/lab", "test-site")
	assert.Assert(t, !strings.Contains(legacy, "allow_changing_bmc_proxy"))
	req.StratumSIMBMCProxy = true
	isolated := buildPrepareLabConfigScript(req, "/source", "/lab", "test-site")
	assert.Assert(t, strings.Contains(isolated, "allow_changing_bmc_proxy = true"))
	assert.Equal(t, stratumSIMBMCProxyCompatibility(false), "")
}

func TestStratumSIMHostLifecycleOnlyDisablesPhysicalValidation(t *testing.T) {
	assert.Equal(t, stratumSIMHostLifecycleCompatibility(false), "")
	root := t.TempDir()
	path := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(path), 0700))
	input := "      [machine_validation_config]\n      enabled = true\n\n      [bom_validation]\n      enabled = true\n"
	assert.NilError(t, os.WriteFile(path, []byte(input), 0600))
	script := "import pathlib, re, sys\nroot = pathlib.Path(sys.argv[1])\n" + stratumSIMHostLifecycleCompatibility(true)
	output, err := exec.Command("python3", "-c", script, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	actual, err := os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, string(actual), strings.Replace(input, "enabled = true", "enabled = false", 1))
}
