// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemohermes

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	deploy_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemoclaw/types"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_nemohermes/types"
	provision_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/provision_nemoclaw_vm/types"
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

func TestApplyDefaultsFromDeployNemoclawResult(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:       defaultStateDir,
			DeploymentName: defaultDeploymentName,
		},
	}

	task.applyDefaultsFromResults(tasks.WorkflowResults{
		DeployNemoclaw: &deploy_types.Result{
			Hostname:    "nemoclaw-host",
			User:        "ubuntu",
			StateDir:    "/var/lib/dante/nemoclaw",
			SandboxName: "existing-sandbox",
		},
	})

	assert.Equal(t, task.conf.Hostname, "nemoclaw-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.StateDir, "/var/lib/dante/nemoclaw")
	assert.Equal(t, task.conf.SandboxName, "existing-sandbox")
	assert.Equal(t, task.conf.DeploymentName, defaultDeploymentName)
}

func TestResolveHostnameFallsBackToProvisionResult(t *testing.T) {
	task := Task{}

	hostname, err := task.resolveHostname(tasks.WorkflowResults{
		ProvisionNemoclawVm: &provision_types.Result{
			PublicIP: "203.0.113.10",
		},
	})

	assert.NilError(t, err)
	assert.Equal(t, hostname, "203.0.113.10")
}

func TestBuildDeployScriptIncludesDefaultAndConfiguredPaths(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:       "/var/lib/dante/nemoclaw-state",
			SandboxName:    "hermes-sandbox",
			DeploymentName: "hermes-deployment",
			ConfigPath:     "/tmp/hermes.yaml",
			DeployCommand:  "echo deploy hermes",
		},
	}

	script := task.buildDeployScript()

	for _, expected := range []string{
		"STATE_DIR='/var/lib/dante/nemoclaw-state'",
		"SANDBOX_NAME='hermes-sandbox'",
		"NEMOHERMES_DEPLOYMENT_NAME='hermes-deployment'",
		"NEMOHERMES_CONFIG_PATH='/tmp/hermes.yaml'",
		"DEPLOY_COMMAND='echo deploy hermes'",
		"json_escape()",
		"deploy_command is required for the custom deploy-nemohermes command path",
		"bash -lc \"$DEPLOY_COMMAND\"",
		"NEMOHERMES_DEPLOY_COMMAND=%s",
	} {
		assert.Assert(t, strings.Contains(script, expected), "script missing %q", expected)
	}
}

func TestResultFromNemoclawDeploy(t *testing.T) {
	result := resultFromNemoclawDeploy(&deploy_types.Result{
		Hostname:    "spark-host",
		User:        "ubuntu",
		StateDir:    "~/.dante/nemoclaw",
		SandboxName: "hermes",
		Metrics:     "~/.dante/nemoclaw/deploy-nemoclaw-metrics.json",
	}, "nemohermes")

	assert.Equal(t, result.Hostname, "spark-host")
	assert.Equal(t, result.User, "ubuntu")
	assert.Equal(t, result.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, result.SandboxName, "hermes")
	assert.Equal(t, result.DeploymentName, "nemohermes")
	assert.Equal(t, result.Command, "NEMOCLAW_AGENT=hermes install.sh")
	assert.Equal(t, result.Metrics, "~/.dante/nemoclaw/deploy-nemoclaw-metrics.json")
}

func TestNemoclawInstallerConfigUsesDeployNemohermesConfig(t *testing.T) {
	falseValue := false
	trueValue := true
	task := Task{
		conf: types.Config{
			Hostname:                "spark-host",
			User:                    "ubuntu",
			SudoPassword:            "sudo-secret",
			RepoURL:                 "https://example.test/NemoClaw.git",
			NemoclawRepoRef:         "v0.0.50",
			NemoclawCredentialsFile: ".nemoclaw_env",
			InstallDir:              "/var/lib/dante/nemoclaw",
			StateDir:                "~/.dante/nemoclaw",
			SandboxName:             "hermes",
			SandboxGPU:              &falseValue,
			PolicyAnswer:            "skip",
			PolicyPresets:           "local-inference,npm",
			InstallTimeoutSeconds:   3600,
			OnboardSessionMode:      "fresh",
			InferenceProvider:       "ollama",
			InferenceModel:          "gpt-oss:20b",
			InferenceEndpointURL:    "http://127.0.0.1:11434",
			OllamaRequireTools:      &falseValue,
			CompatibleAPIKey:        "dummy",
			InferenceProxyEnabled:   &trueValue,
			PublicDashboardForward:  &falseValue,
			NVIDIAAPIKey:            "nvapi-test",
		},
	}

	config := task.nemoclawInstallerConfig()

	assert.Equal(t, config.Hostname, "spark-host")
	assert.Equal(t, config.RepoURL, "https://example.test/NemoClaw.git")
	assert.Equal(t, config.NemoclawRepoRef, "v0.0.50")
	assert.Equal(t, config.NemoclawCredentialsFile, ".nemoclaw_env")
	assert.Equal(t, config.SandboxName, "hermes")
	assert.Equal(t, config.InferenceProvider, "ollama")
	assert.Equal(t, config.InferenceModel, "gpt-oss:20b")
	assert.Equal(t, config.InferenceEndpointURL, "http://127.0.0.1:11434")
	assert.Assert(t, config.OllamaRequireTools != nil && !*config.OllamaRequireTools)
	assert.Equal(t, config.PolicyPresets, "local-inference,npm")
	assert.Equal(t, config.AgentName, "hermes")
	assert.Assert(t, config.HermesDashboardEnabled != nil && *config.HermesDashboardEnabled)
	assert.Equal(t, config.HermesDashboardPort, 9119)
	assert.Equal(t, config.NVIDIAAPIKey, "nvapi-test")
	assert.Assert(t, config.SandboxGPU != nil && !*config.SandboxGPU)
	assert.Assert(t, config.InferenceProxyEnabled != nil && *config.InferenceProxyEnabled)
}
