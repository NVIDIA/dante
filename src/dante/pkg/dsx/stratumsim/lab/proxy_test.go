// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestNicoCoreMutableBMCProxyCompatibilityAddsSiteExplorerOptInIdempotently(t *testing.T) {
	root := t.TempDir()
	coreValues := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
	assert.NilError(t, os.MkdirAll(filepath.Dir(coreValues), 0o755))
	assert.NilError(t, os.WriteFile(coreValues, []byte(`nico-api:
  siteConfig:
    nicoApiSiteConfig: |
      sitename = "nico-local-lab"

      [site_explorer]
      run_interval = "30s"

      [machine_state_controller]
      failure_retry_time = "90m"
`), 0o644))

	python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" +
		nicoCoreMutableBMCProxyCompatibilityPython
	output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	firstContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	first := string(firstContent)
	assert.Equal(t, strings.Count(first, "allow_changing_bmc_proxy = true"), 1)
	assert.Assert(t, strings.Index(first, "[site_explorer]") < strings.Index(first, "allow_changing_bmc_proxy = true"))
	assert.Assert(t, strings.Index(first, "allow_changing_bmc_proxy = true") < strings.Index(first, "[machine_state_controller]"))

	output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
	assert.NilError(t, err, string(output))
	secondContent, err := os.ReadFile(coreValues)
	assert.NilError(t, err)
	assert.Equal(t, string(secondContent), first)
}
