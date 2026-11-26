// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestCoreDPFConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, rootConfig, dpfConfig, wantError string
	}{
		{name: "upstream markers", dpfConfig: "#dpf# [dpf]\n#dpf# enabled = true\n#dpf# docker_image_pull_secret = \"nico-pull-secret\""},
		{name: "active disabled", rootConfig: "allow_insecure_discovery = false\n", dpfConfig: "[dpf]\nenabled = false # enable this\ndocker_image_pull_secret = \"nico-pull-secret\""},
		{name: "active enabled", dpfConfig: "[dpf]\nenabled = true\ndocker_image_pull_secret = \"nico-pull-secret\""},
		{name: "missing table", dpfConfig: "# no DPF template", wantError: "exactly one NICo Core [dpf] table"},
		{name: "duplicate tables", dpfConfig: "[dpf]\nenabled = true\n[dpf]\nenabled = true", wantError: "exactly one NICo Core [dpf] table"},
		{name: "missing enabled", dpfConfig: "[dpf]\n[dpf.services]\nenabled = true", wantError: "exactly one boolean"},
		{name: "duplicate enabled", dpfConfig: "[dpf]\nenabled = true\nenabled = false", wantError: "exactly one boolean"},
		{name: "non boolean", dpfConfig: "[dpf]\nenabled = \"true\"", wantError: "exactly one boolean"},
		{name: "insecure discovery conflict", rootConfig: "allow_insecure_discovery = true\n", dpfConfig: "[dpf]\nenabled = true", wantError: "secure discovery requirement"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			valuesPath := filepath.Join(root, "helm-prereqs", "values", "nico-core.yaml")
			assert.NilError(t, os.MkdirAll(filepath.Dir(valuesPath), 0o755))
			site := "sitename = \"test\"\n" + test.rootConfig + "[site_explorer]\nrun_interval = \"30s\"\n" + test.dpfConfig + "\n[dpf.services.dpu_agent]\nhelm_version = \"keep-me\"\n"
			original := "nico-api:\n  siteConfig:\n    nicoApiSiteConfig: |\n      " + strings.ReplaceAll(strings.TrimSuffix(site, "\n"), "\n", "\n      ") + "\nother-component:\n  enabled: false\n  #dpf# outside: untouched\n"
			assert.NilError(t, os.WriteFile(valuesPath, []byte(original), 0o644))
			python := "from pathlib import Path\nimport re, sys\nroot = Path(sys.argv[1])\n" + nicoCoreDPFConfigurationPython
			output, err := exec.Command("python3", "-c", python, root).CombinedOutput()
			if test.wantError != "" {
				assert.Assert(t, err != nil)
				assert.Assert(t, strings.Contains(string(output), test.wantError), string(output))
				return
			}
			assert.NilError(t, err, string(output))
			first, err := os.ReadFile(valuesPath)
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(string(first), "other-component:\n  enabled: false\n  #dpf# outside: untouched\n"))
			// Parse the generated TOML independently of the transform to check scope.
			check := `import pathlib, sys, textwrap, tomllib
values = pathlib.Path(sys.argv[1]).read_text()
site = values.split('nicoApiSiteConfig: |\n', 1)[1].split('other-component:', 1)[0]
config = tomllib.loads(textwrap.dedent(site))
assert config['allow_insecure_discovery'] is False
assert config['dpf']['enabled'] is True
assert config['dpf']['docker_image_pull_secret'] == 'nico-pull-secret'
assert config['dpf']['services']['dpu_agent']['helm_version'] == 'keep-me'
assert config['site_explorer']['run_interval'] == '30s'
`
			output, err = exec.Command("python3", "-c", check, valuesPath).CombinedOutput()
			assert.NilError(t, err, string(output))
			output, err = exec.Command("python3", "-c", python, root).CombinedOutput()
			assert.NilError(t, err, string(output))
			second, err := os.ReadFile(valuesPath)
			assert.NilError(t, err)
			assert.Equal(t, string(second), string(first))
		})
	}
}

func TestLabConfigSelectsDPFTransform(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		script, err := BuildPrepareLabConfigScript(LabConfigRequest{DPFEnabled: enabled}, "/source", "/output", "test")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, strings.Contains(script, nicoCoreDPFConfigurationPython), enabled)
		assert.Assert(t, strings.Contains(script, nicoCoreSecureDiscoveryConfigurationPython))
		assert.Assert(t, !strings.Contains(script, "discovery_value = 'true'"))
		assert.Assert(t, !strings.Contains(script, "machine-a-tron"))
	}
}
