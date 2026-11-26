// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_openshell

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_openshell/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestBuildDeployScriptInstallsOpenShellInExpectedPaths(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:         "spark-host",
			User:             "spark-user",
			SudoPassword:     "secret",
			StateDir:         "~/.dante/nemoclaw",
			OpenShellVersion: "v0.0.39",
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "OPENSHELL_VERSION='v0.0.39'"))
	assert.Assert(t, strings.Contains(script, "https://github.com/NVIDIA/OpenShell/releases/download/v${requested_version}/${asset}"))
	assert.Assert(t, strings.Contains(script, "install -m 755 \"$tmpdir/openshell\" \"$HOME/.local/bin/openshell\""))
	assert.Assert(t, strings.Contains(script, "sudo_cmd install -m 755 \"$tmpdir/openshell\" /usr/local/bin/openshell"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd install -m 755 \"$tmpdir/openshell\" /root/.local/bin/openshell"))
	assert.Assert(t, strings.Contains(script, "installed_openshell_version=\"$(openshell --version 2>/dev/null | awk '{print $2}' || true)\""))
	assert.Assert(t, strings.Contains(script, "installed_root_openshell_version=\"$(sudo_cmd env PATH=\"/root/.local/bin:/usr/local/bin:/usr/bin:/bin:$PATH\" openshell --version 2>/dev/null | awk '{print $2}' || true)\""))
	assert.Assert(t, strings.Contains(script, "METRICS_PATH=\"$STATE_DIR/deploy-openshell-metrics.json\""))
}

func TestResolveHostnameUsesProvisionResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{PublicIP: "203.0.113.10"},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "203.0.113.10")
}

func TestNormalizeRemoteStateDir(t *testing.T) {
	assert.Equal(t, normalizeRemoteStateDir(""), defaultStateDir)
	assert.Equal(t, normalizeRemoteStateDir("/home/example-user/~/.dante/nemoclaw"), "~/.dante/nemoclaw")
}
