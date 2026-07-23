// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_vllm

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/deploy_vllm/types"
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
	assert.Assert(t, results.DeployVllm == nil)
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
	assert.Equal(t, task.conf.Image, "vllm/vllm-openai:latest")
	assert.Equal(t, task.conf.ContainerName, "vllm")
	assert.Equal(t, task.conf.CacheVolumeName, "vllm-huggingface")
	assert.Equal(t, task.conf.ListenHost, "0.0.0.0")
	assert.Equal(t, task.conf.Port, 8000)
	assert.Equal(t, task.conf.StartupTimeoutSeconds, 900)
	assert.Equal(t, task.conf.SmokeTestPrompt, "Reply with OK.")
}

func TestEndpointHostUsesLoopbackForWildcardListen(t *testing.T) {
	task := Task{
		conf: types.Config{
			Hostname:   "spark-host",
			ListenHost: "0.0.0.0",
			Port:       8000,
		},
	}

	assert.Equal(t, task.openAIBaseURL(), "http://127.0.0.1:8000/v1")
}

func TestBuildDeployScriptConfiguresServiceAndOpaqueVLLMArgs(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:              "~/state",
			Image:                 "vllm/vllm-openai:test",
			ContainerName:         "vllm-test",
			CacheVolumeName:       "vllm-cache-test",
			ListenHost:            "0.0.0.0",
			Port:                  8001,
			StartupTimeoutSeconds: 1200,
			VLLMArgs: map[string]any{
				"bar_baz":               "qux",
				"disable_log_requests":  false,
				"enable_prefix_caching": true,
				"foo":                   "bar",
				"max_num_seqs":          16,
				"repeat_arg":            []any{"one", "two"},
			},
			ExtraArgs:  []string{"--gpu-memory-utilization", "0.90", " "},
			UseGPUs:    boolPtr(true),
			UseHostIPC: boolPtr(true),
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, strings.Contains(script, "Validating Docker prerequisites"))
	assert.Assert(t, strings.Contains(script, "NVIDIA container runtime tooling was not detected"))
	assert.Assert(t, strings.Contains(script, "docker_cmd pull \"$IMAGE\""))
	assert.Assert(t, strings.Contains(script, `{{index .Config.Labels "io.nvidia.dante.managed"}}`))
	assert.Assert(t, strings.Contains(script, "--label io.nvidia.dante.managed=true --label io.nvidia.dante.task=deploy-vllm"))
	assert.Assert(t, strings.Contains(script, "not managed by Dante; refusing to remove it"))
	assert.Assert(t, strings.Contains(script, "remove stale container publishing host port"))
	assert.Assert(t, strings.Contains(script, "-v \"${CACHE_VOLUME_NAME}:/root/.cache/huggingface\""))
	assert.Assert(t, strings.Contains(script, "run_args+=(--gpus=all)"))
	assert.Assert(t, strings.Contains(script, "run_args+=(--ipc=host)"))
	assert.Assert(t, strings.Contains(script, "server_args=(--host 0.0.0.0 --port 8000)"))
	assert.Assert(t, !strings.Contains(script, "server_args+=(--model \"$MODEL\")"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--bar-baz')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('qux')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--enable-prefix-caching')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--foo')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('bar')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--max-num-seqs')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('16')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--repeat-arg')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('one')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('two')"))
	assert.Assert(t, !strings.Contains(script, "server_args+=('--disable-log-requests')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--gpu-memory-utilization')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('0.90')"))
	assert.Assert(t, !strings.Contains(script, "server_args+=(' ')"))
	assert.Assert(t, strings.Contains(script, "METRICS_PATH=\"$VLLM_STATE_DIR/metrics.json\""))
	assert.Assert(t, strings.Contains(script, "PROVIDER_ARGS_HASH="))
	assert.Assert(t, strings.Contains(script, "write_capacity_snapshot \"$VLLM_STATE_DIR/capacity-after-load.json\""))
	assert.Assert(t, strings.Contains(script, "write_metrics \"success\""))
	assert.Assert(t, strings.Contains(script, "http://127.0.0.1:8000/health"))
	assert.Assert(t, strings.Contains(script, "SMOKE_TEST_INFERENCE=true"))
	assert.Assert(t, strings.Contains(script, "/v1/models"))
	assert.Assert(t, strings.Contains(script, "/models"))
	assert.Assert(t, strings.Contains(script, "first_model_id_from_response"))
	assert.Assert(t, !strings.Contains(script, `sed -n 's/.*"id"`))
	assert.Assert(t, strings.Contains(script, `chat_completions_url="${models_url%/models}/chat/completions"`))
	assert.Assert(t, strings.Contains(script, `"max_tokens":8`))
	assert.Assert(t, strings.Contains(script, "$chat_completions_url"))
	assert.Assert(t, strings.Contains(script, "inference-smoke-test.json"))
	assert.Assert(t, strings.Contains(script, "WARNING: vLLM inference smoke test failed but deploy will continue"))
	assert.Assert(t, strings.Contains(script, `"failure_reason": failure_reason`))
	assert.Assert(t, !strings.Contains(script, `exit "$smoke_status"`))
	assert.Assert(t, strings.Contains(script, `"content"[[:space:]]*:[[:space:]]*"[^"]+`))
	assert.Assert(t, strings.Contains(script, "OpenAI-compatible API"))
}

func TestBuildDeployScriptDoesNotInterpretProviderNativeArgs(t *testing.T) {
	task := Task{
		conf: types.Config{
			VLLMArgs: map[string]any{
				"alpha":       "beta",
				"gamma_delta": 2,
				"truthy":      true,
			},
		},
	}

	script := task.buildDeployScript()

	assert.Assert(t, !strings.Contains(script, "server_args+=(--model \"$MODEL\")"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--alpha')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('beta')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--gamma-delta')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('2')"))
	assert.Assert(t, strings.Contains(script, "server_args+=('--truthy')"))
}

func boolPtr(value bool) *bool {
	return &value
}
