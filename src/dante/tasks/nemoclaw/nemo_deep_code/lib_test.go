// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nemo_deep_code

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/nemo_deep_code/types"
	"gotest.tools/v3/assert"
)

func TestTask_GetName(t *testing.T) {
	task := Task{}
	assert.Equal(t, task.GetName(), TaskName)
}

func TestRunSkipsWhenSkipPointerIsTrue(t *testing.T) {
	task := Task{
		conf: types.Config{
			Skip: boolPtr(true),
		},
	}

	results, err := task.Run(tasks.WorkflowResults{})

	assert.NilError(t, err)
	assert.Assert(t, results.NemoDeepCode == nil)
}

func TestApplyDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "ubuntu"
	task.workflowConf.SSH.Password = "ssh-password"
	task.workflowConf.Tasks.DeployNemoclaw.SandboxName = "nemoclaw"

	task.applySSHDefaults()
	task.applyStaticDefaults()
	task.applyDefaultsFromResults(tasks.WorkflowResults{})

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.SudoPassword, "ssh-password")
	assert.Equal(t, task.conf.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, task.conf.ArtifactDir, "~/.dante/nemoclaw/nemo-deep-code")
	assert.Equal(t, task.conf.SandboxName, "nemoclaw")
	assert.Equal(t, task.conf.WorkingDir, "/sandbox")
	assert.Equal(t, task.conf.ConfigPath, "/sandbox/.deepagents/config.toml")
	assert.Equal(t, task.conf.TimeoutSeconds, 600)
	assert.Equal(t, task.conf.Repetitions, 1)
	assert.Equal(t, task.conf.ParallelWorkers, 1)
	assert.Equal(t, *task.conf.Fixture.ResetBetweenRuns, true)
	assert.Equal(t, *task.conf.FailOnPromptFailure, true)
	assert.Equal(t, *task.conf.RequireDeepAgentsConfig, true)
	assert.Equal(t, len(task.conf.Prompts), 1)
	assert.Equal(t, task.conf.Prompts[0].Name, "nemo-deep-code-smoke")
	assert.Equal(t, task.conf.Prompts[0].Prompt, "Reply exactly: NEMO_DEEP_CODE_OK")
}

func TestBuildDeepCodeScriptContainsDcodeFlowAndPrompts(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:    "~/state",
			ArtifactDir: "~/state/nemo-deep-code",
			SandboxName: "deep-code-sandbox",
			WorkingDir:  "/sandbox/repo",
			ConfigPath:  "/sandbox/.deepagents/config.toml",
			Prompts: []types.PromptConfig{{
				Name:               "repo-summary",
				Prompt:             "Summarize this repository.",
				WorkingDir:         "/sandbox/repo",
				TimeoutSeconds:     120,
				Repetitions:        2,
				ExpectedSubstrings: []string{"summary"},
				ForbiddenRegex:     []string{"Traceback"},
			}},
			TimeoutSeconds:  300,
			Repetitions:     3,
			ParallelWorkers: 2,
			Fixture: types.FixtureConfig{
				Source:      "/sandbox/fixtures/repo",
				Destination: "/tmp/deep-code-fixtures",
			},
		},
	}
	task.applyStaticDefaults()

	script := task.buildDeepCodeScript()

	for _, needle := range []string{
		"NEMO_DEEP_CODE_CONFIG_B64",
		"openshell",
		"sandbox",
		"ssh-config",
		"remote_command = \"sh -lc \" + shlex.quote(command)",
		"sandbox_use_sudo = choose_sandbox_ssh_mode(ssh_config_path, ssh_host, ssh_config_sudo)",
		"command -v dcode",
		"dcode -n",
		"deepagents_config_present",
		"ThreadPoolExecutor",
		"expected_substrings",
		"prompt_wall_clock_p50_seconds",
		"summary_rows",
		"metrics.json",
		"summary.json",
		"final-report.md",
	} {
		assert.Assert(t, strings.Contains(script, needle), "script missing %q", needle)
	}
	encoded := encodedConfigFromScript(t, script)
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	assert.NilError(t, err)
	var payload map[string]any
	assert.NilError(t, json.Unmarshal(decoded, &payload))
	assert.Equal(t, payload["sandbox_name"], "deep-code-sandbox")
	assert.Equal(t, payload["working_dir"], "/sandbox/repo")
	assert.Equal(t, payload["deepagents_config_path"], "/sandbox/.deepagents/config.toml")
	assert.Equal(t, payload["timeout_seconds"], float64(300))
	assert.Equal(t, payload["repetitions"], float64(3))
	assert.Equal(t, payload["parallel_workers"], float64(2))
	fixture := payload["fixture"].(map[string]any)
	assert.Equal(t, fixture["source"], "/sandbox/fixtures/repo")
	assert.Equal(t, fixture["destination"], "/tmp/deep-code-fixtures")
	prompts := payload["prompts"].([]any)
	prompt := prompts[0].(map[string]any)
	assert.Equal(t, prompt["name"], "repo-summary")
	assert.Equal(t, prompt["prompt"], "Summarize this repository.")
	assert.Equal(t, prompt["working_dir"], "/sandbox/repo")
	assert.Equal(t, prompt["timeout_seconds"], float64(120))
	assert.Equal(t, prompt["repetitions"], float64(2))
	assert.Equal(t, prompt["expected_substrings"].([]any)[0], "summary")
	assert.Equal(t, prompt["forbidden_regex"].([]any)[0], "Traceback")
	assert.Assert(t, strings.Contains(string(decoded), "repo-summary"))
	assert.Assert(t, strings.Contains(string(decoded), "Summarize this repository."))
}

func boolPtr(value bool) *bool {
	return &value
}

func encodedConfigFromScript(t *testing.T, script string) string {
	t.Helper()
	for _, line := range strings.Split(script, "\n") {
		if strings.HasPrefix(line, "export NEMO_DEEP_CODE_CONFIG_B64='") && strings.HasSuffix(line, "'") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "export NEMO_DEEP_CODE_CONFIG_B64='"), "'")
		}
	}
	t.Fatalf("NEMO_DEEP_CODE_CONFIG_B64 assignment not found")
	return ""
}
