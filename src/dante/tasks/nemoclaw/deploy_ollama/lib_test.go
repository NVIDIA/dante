// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ollama

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_ollama/types"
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
	assert.Assert(t, results.DeployOllama == nil)
}

func TestApplySSHDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{},
		workflowConf: tasks.WorkflowConfig{
			SSH: tasks.ClientConfig{}.SSH,
		},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "ubuntu"
	task.workflowConf.SSH.Password = "ssh-password"

	task.applySSHDefaults()

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.SudoPassword, "ssh-password")
	assert.Equal(t, task.conf.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, task.conf.Image, "ollama/ollama:latest")
	assert.Equal(t, task.conf.ContainerName, "ollama")
	assert.Equal(t, task.conf.VolumeName, "ollama")
	assert.Equal(t, task.conf.ListenHost, "0.0.0.0")
	assert.Equal(t, task.conf.Port, 11434)
	assert.Equal(t, task.conf.SmokeTestPrompt, "Reply with OK.")
}

func TestEndpointHostUsesLoopbackForWildcardListen(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:   "spark-host",
			ListenHost: "0.0.0.0",
			Port:       11434,
		},
	}

	assert.Equal(t, task.nativeBaseURL(), "http://127.0.0.1:11434")
	assert.Equal(t, task.openAIBaseURL(), "http://127.0.0.1:11434/v1")
}

func TestBuildDeployScriptConfiguresServiceAndOpaqueOllamaArgs(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:      "~/state",
			Image:         "ollama/ollama:test",
			ContainerName: "ollama-test",
			VolumeName:    "ollama-test",
			ListenHost:    "0.0.0.0",
			Port:          11435,
			OllamaArgs: map[string]any{
				"bar_baz":    "qux",
				"empty":      "",
				"keep_alive": "10m",
				"repeat_arg": []any{"one", "two"},
				"verbose":    true,
			},
			PreloadModels: []string{"gpt-oss:20b", "  ", "qwen2.5:14b"},
			ContainerEnv: map[string]string{
				"OLLAMA_CONTEXT_LENGTH": "16384",
				"  ":                    "skipme",
			},
			UseGPUs: boolPtr(true),
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "Validating Docker prerequisites"))
	assert.Assert(t, strings.Contains(script, "NVIDIA container runtime tooling was not detected"))
	assert.Assert(t, strings.Contains(script, "docker_cmd pull \"$IMAGE\""))
	assert.Assert(t, strings.Contains(script, "-v \"${VOLUME_NAME}:/root/.ollama\""))
	assert.Assert(t, strings.Contains(script, "-e \"OLLAMA_HOST=0.0.0.0:11434\""))
	assert.Assert(t, strings.Contains(script, "NVIDIA_RUNTIME_REGISTERED=true"))
	assert.Assert(t, strings.Contains(script, "run_args+=(--gpus=all)"))
	assert.Assert(t, strings.Contains(script, "run_args+=(--runtime=nvidia)"))
	assert.Assert(t, strings.Contains(script, "OLLAMA_LLM_LIBRARY=\"cuda_v13\""))
	assert.Assert(t, strings.Contains(script, "run_args+=(-e \"OLLAMA_LLM_LIBRARY=$OLLAMA_LLM_LIBRARY\")"))
	assert.Assert(t, strings.Contains(script, "Stopping host ollama.service so the managed Docker container can bind"))
	assert.Assert(t, strings.Contains(script, "sudo_cmd systemctl stop ollama.service"))
	assert.Assert(t, strings.Contains(script, "ollama_args=(serve)"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('--bar-baz')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('qux')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('--keep-alive')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('10m')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('--repeat-arg')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('one')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('two')"))
	assert.Assert(t, strings.Contains(script, "ollama_args+=('--verbose')"))
	assert.Assert(t, !strings.Contains(script, "ollama_args+=('--empty')"))
	assert.Assert(t, strings.Contains(script, "container_env+=('OLLAMA_CONTEXT_LENGTH=16384')"))
	assert.Assert(t, !strings.Contains(script, "container_env+=('  =skipme')"))
	assert.Assert(t, strings.Contains(script, "run_args+=(-e \"$env_kv\")"))
	assert.Assert(t, strings.Contains(script, "docker_cmd \"${run_args[@]}\" \"$IMAGE\" \"${ollama_args[@]}\""))
	assert.Assert(t, strings.Contains(script, "preload_models+=('gpt-oss:20b')"))
	assert.Assert(t, strings.Contains(script, "preload_models+=('qwen2.5:14b')"))
	assert.Assert(t, !strings.Contains(script, "preload_models+=('  ')"))
	assert.Assert(t, strings.Contains(script, "Preloading Ollama models"))
	assert.Assert(t, strings.Contains(script, "docker_cmd exec \"$CONTAINER_NAME\" ollama pull \"$preload_model\""))
	assert.Assert(t, strings.Contains(script, "METRICS_PATH=\"$OLLAMA_STATE_DIR/metrics.json\""))
	assert.Assert(t, strings.Contains(script, "PROVIDER_ARGS_HASH="))
	assert.Assert(t, strings.Contains(script, "write_capacity_snapshot \"$OLLAMA_STATE_DIR/capacity-after-load.json\""))
	assert.Assert(t, strings.Contains(script, "write_metrics \"success\""))
	assert.Assert(t, !strings.Contains(script, "PULL_MODELS"))
	assert.Assert(t, strings.Contains(script, "SMOKE_TEST_INFERENCE=true"))
	assert.Assert(t, !strings.Contains(script, "SMOKE_TEST_MODEL="))
	assert.Assert(t, strings.Contains(script, "/api/tags"))
	assert.Assert(t, strings.Contains(script, "smoke_model="))
	assert.Assert(t, strings.Contains(script, `"num_predict":8`))
	assert.Assert(t, strings.Contains(script, "/api/generate"))
	assert.Assert(t, strings.Contains(script, "inference-smoke-test.json"))
	assert.Assert(t, strings.Contains(script, `"response"[[:space:]]*:[[:space:]]*"[^"]+`))
	assert.Assert(t, strings.Contains(script, "WARNING: Ollama inference smoke test failed but deploy will continue"))
	assert.Assert(t, strings.Contains(script, "generate response did not contain a non-empty response field"))
	assert.Assert(t, !strings.Contains(script, `exit "$smoke_status"`))
	assert.Assert(t, strings.Contains(script, "OpenAI-compatible API"))
}

func boolPtr(value bool) *bool {
	return &value
}
