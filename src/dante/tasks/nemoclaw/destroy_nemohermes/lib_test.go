// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemohermes

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	deploy_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	deploy_nemohermes_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemohermes/types"
	destroy_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemoclaw/types"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/destroy_nemohermes/types"
	"gotest.tools/v3/assert"
)

func TestTaskGetName(t *testing.T) {
	task := Task{}

	assert.Equal(t, task.GetName(), TaskName)
}

func TestApplySSHDefaults(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.ClientConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "spark-user"
	task.workflowConf.SSH.Password = "sudo-secret"

	task.applySSHDefaults()

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "spark-user")
	assert.Equal(t, task.conf.SudoPassword, "sudo-secret")
	assert.Equal(t, task.conf.StateDir, defaultStateDir)
	assert.Equal(t, task.conf.SandboxName, defaultSandboxName)
	assert.Equal(t, task.conf.DeploymentName, defaultDeploymentName)
}

func TestApplyDefaultsFromDeployNemohermesResult(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:       defaultStateDir,
			DeploymentName: defaultDeploymentName,
		},
	}

	task.applyDefaultsFromResults(tasks.WorkflowResults{
		DeployNemohermes: &deploy_nemohermes_types.Result{
			Hostname:       "hermes-host",
			User:           "ubuntu",
			StateDir:       "/var/lib/dante/nemoclaw",
			SandboxName:    "hermes-sandbox",
			DeploymentName: "hermes-deployment",
		},
		DeployNemoclaw: &deploy_types.Result{
			Hostname:    "nemoclaw-host",
			User:        "nemoclaw-user",
			StateDir:    "/tmp/nemoclaw",
			SandboxName: "nemoclaw-sandbox",
		},
	})

	assert.Equal(t, task.conf.Hostname, "hermes-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.StateDir, "/var/lib/dante/nemoclaw")
	assert.Equal(t, task.conf.SandboxName, "hermes-sandbox")
	assert.Equal(t, task.conf.DeploymentName, "hermes-deployment")
}

func TestResolveHostnameFallsBackToDeployNemoclawResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		DeployNemoclaw: &deploy_types.Result{
			Hostname: "nemoclaw-host",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "nemoclaw-host")
}

func TestBuildDestroyScriptIncludesDefaultAndConfiguredPaths(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:       "/tmp/nemoclaw-state",
			SandboxName:    "hermes-sandbox",
			DeploymentName: "hermes-deployment",
			DestroyCommand: "echo destroy hermes",
		},
	}

	script := task.buildDestroyScript()

	for _, expected := range []string{
		"STATE_DIR='/tmp/nemoclaw-state'",
		"SANDBOX_NAME='hermes-sandbox'",
		"NEMOHERMES_DEPLOYMENT_NAME='hermes-deployment'",
		"DESTROY_COMMAND='echo destroy hermes'",
		"json_escape()",
		"destroy_command is required for the custom destroy-nemohermes command path",
		"bash -lc \"$DESTROY_COMMAND\"",
		"NEMOHERMES_DESTROY_COMMAND=%s",
	} {
		assert.Assert(t, strings.Contains(script, expected), "script missing %q", expected)
	}
}

func TestResultFromNemoclawDestroy(t *testing.T) {
	result := resultFromNemoclawDestroy(&destroy_types.Result{
		Hostname:    "spark-host",
		StateDir:    "~/.dante/nemoclaw",
		SandboxName: "hermes",
	}, "ubuntu", "nemohermes")

	assert.Equal(t, result.Hostname, "spark-host")
	assert.Equal(t, result.User, "ubuntu")
	assert.Equal(t, result.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, result.SandboxName, "hermes")
	assert.Equal(t, result.DeploymentName, "nemohermes")
	assert.Equal(t, result.Command, "destroy-nemoclaw cleanup")
}
