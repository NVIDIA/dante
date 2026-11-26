// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_openshell

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_openshell/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestBuildDestroyScriptRemovesExpectedPaths(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:     "spark-host",
			User:         "spark-user",
			SudoPassword: "secret",
			StateDir:     "~/.dante/nemoclaw",
		},
	}

	script := task.buildDestroyScript()

	assert.Assert(t, strings.Contains(script, "rm -f \"$HOME/.local/bin/openshell\""))
	assert.Assert(t, strings.Contains(script, "sudo_cmd rm -f /usr/local/bin/openshell"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd rm -f /root/.local/bin/openshell"))
	assert.Assert(t, strings.Contains(script, "METRICS_PATH=\"$STATE_DIR/destroy-openshell-metrics.json\""))
	assert.Assert(t, strings.Contains(script, "REMOVED_USER_BINARY=%s"))
}

func TestResolveHostnameUsesProvisionResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{Hostname: "spark-host"},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "spark-host")
}

func TestBoolShellAssignment(t *testing.T) {
	assert.Equal(t, boolShellAssignment("REMOVE_USER_BINARY", true), "REMOVE_USER_BINARY=true\n")
	assert.Equal(t, boolShellAssignment("REMOVE_USER_BINARY", false), "REMOVE_USER_BINARY=false\n")
}
