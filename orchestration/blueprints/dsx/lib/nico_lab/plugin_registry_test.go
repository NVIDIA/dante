// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestLabRegistryPolicy(t *testing.T) {
	req := LabConfigRequest{}
	original, err := BuildPrepareLabConfigScript(req, "/src", "/out", "test")
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(original, "configure_local_plugin_registry"))
	req.LocalRegistryEndpoint = "local.example:5042"
	script, err := BuildPrepareLabConfigScript(req, "/src", "/out", "test")
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(script, `configure_local_plugin_registry(root, "local.example:5042")`))
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	assert.NilError(t, err, string(out))

	// Exercise the TOML transformation independently of host provisioning.
	cmd = exec.Command("python3", "-c", pluginRegistryPython+`
registry = 'local.example:5042'
section = '[machine_validation_config]\n'
settings = 'enabled = false\nallow_full_host = false\n'
other = '[other]\napproved_plugin_registries = ["unrelated"]\n'
for initial, expected in [
    (section + settings + 'approved_plugin_registries = [\n  "custom", # existing\n]\n' + other, [registry, 'custom']),
    (section + settings + other, ['base', registry]),
    (other, ['base', registry]),
    (section + 'approved_plugin_registries = []\n' + other, [registry]),
]:
    result = trust_local_plugin_registry(initial, registry, lambda: ['base'])
    wanted = tomllib.loads(initial)
    wanted.setdefault('machine_validation_config', {})['approved_plugin_registries'] = expected
    assert tomllib.loads(result) == wanted
    assert trust_local_plugin_registry(result, registry.upper(), lambda: ['base']) == result
    if '# existing' in initial:
        assert '# existing' in result
assert trust_local_plugin_registry(section, registry, lambda: [registry.upper()]) == section
`)
	out, err = cmd.CombinedOutput()
	assert.NilError(t, err, string(out))
}
