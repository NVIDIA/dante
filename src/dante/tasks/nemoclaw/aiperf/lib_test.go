// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aiperf

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/aiperf/types"
	"gotest.tools/v3/assert"
)

func TestHeaderProxyForwardsSSEBeforeUpstreamCompletes(t *testing.T) {
	script := (&Task{}).buildBenchmarkScript()
	parts := strings.SplitN(script, "python3 - <<'PY'\n", 2)
	assert.Equal(t, len(parts), 2)
	python := strings.SplitN(parts[1], "\nPY\n", 2)[0]
	path := filepath.Join(t.TempDir(), "benchmark.py")
	assert.NilError(t, os.WriteFile(path, []byte(python), 0600))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "python3", "testdata/header_proxy_streaming.py", path).CombinedOutput()
	assert.NilError(t, err, string(output))
}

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
	assert.Assert(t, results.Aiperf == nil)
}

func TestApplySSHDefaultsAndStaticDefaults(t *testing.T) {
	task := Task{
		conf: types.Config{},
	}
	task.workflowConf.SSH.IPAddress = "spark-host"
	task.workflowConf.SSH.User = "ubuntu"
	task.workflowConf.SSH.Password = "ssh-password"

	task.applySSHDefaults()
	task.applyStaticDefaults()

	assert.Equal(t, task.conf.Hostname, "spark-host")
	assert.Equal(t, task.conf.User, "ubuntu")
	assert.Equal(t, task.conf.SudoPassword, "ssh-password")
	assert.Equal(t, task.conf.StateDir, "~/.dante/nemoclaw")
	assert.Equal(t, task.conf.ArtifactDir, "~/.dante/nemoclaw/aiperf/artifacts")
	assert.Equal(t, task.conf.Runner, "docker")
	assert.Equal(t, task.conf.ContainerImage, "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0")
	assert.Equal(t, *task.conf.PullContainerImage, true)
	assert.Equal(t, *task.conf.ContainerUseGPUs, true)
	assert.Equal(t, task.conf.AIPerfBinary, "aiperf")
	assert.Equal(t, *task.conf.InstallIfMissing, false)
	assert.Equal(t, *task.conf.SkipUnreachableTargets, false)
	assert.Equal(t, *task.conf.RunIsolationBenchmarks, true)
	assert.Equal(t, *task.conf.WarnOnlyAgentFailuresWithIsolation, true)
	assert.Equal(t, task.conf.AIPerfPackage, "aiperf")
	assert.Equal(t, task.conf.AIPerfVenv, "~/.dante/nemoclaw/aiperf/venv")
	assert.Equal(t, task.conf.EndpointType, "chat")
	assert.Equal(t, task.conf.UI, "none")
	assert.Equal(t, task.conf.RequestCount, 20)
	assert.Equal(t, task.conf.WarmupRequests, 0)
	assert.Equal(t, task.conf.TimeoutSeconds, 3600)
	assert.Equal(t, task.conf.EndpointTimeoutSeconds, 300)
	assert.Equal(t, task.conf.HeaderProxyTimeoutSeconds, 300)
	assert.DeepEqual(t, task.conf.Concurrency, []int{1})
	assert.DeepEqual(t, task.conf.InputTokens, []int{200})
	assert.DeepEqual(t, task.conf.OutputTokens, []int{128})
}

func TestApplyStaticDefaultsRaisesRequestCountToMaxConcurrency(t *testing.T) {
	task := Task{
		conf: types.Config{
			RequestCount: 20,
			Concurrency:  []int{1, 25, 50},
		},
	}

	task.applyStaticDefaults()

	assert.Equal(t, task.conf.RequestCount, 50)
}

func TestBuildBenchmarkScriptContainsTargetMatrix(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:               "~/state",
			ArtifactDir:            "~/state/aiperf/raw",
			Runner:                 "docker",
			ContainerImage:         "nvcr.io/nvidia/ai-dynamo/aiperf:0.8.0",
			OpenAIBaseURL:          "http://127.0.0.1:11434/v1",
			SkipUnreachableTargets: boolPtr(true),
			Targets: map[string]types.TargetConfig{
				"ollama-direct": {
					Group:                  "direct",
					Provider:               "ollama",
					BaseURL:                "http://127.0.0.1:11434/v1",
					Models:                 []string{"gpt-oss:20b"},
					RequireModelsAvailable: boolPtr(true),
				},
				"openclaw-agent": {
					Group:   "agent",
					Agent:   "openclaw",
					BaseURL: "http://127.0.0.1:18789/v1",
					Headers: map[string]string{
						"Authorization":       "Bearer ${OPENCLAW_GATEWAY_TOKEN}",
						"x-openclaw-agent-id": "main",
					},
					RequestBodyOverrides: map[string]any{
						"chat_template_kwargs": map[string]any{
							"enable_thinking": false,
						},
					},
					ExtraArgs: []string{"--ignore-eos"},
				},
			},
		},
	}

	script := task.buildBenchmarkScript()

	for _, needle := range []string{
		`"skip_unreachable_targets":true`,
		`rm -f "$METRICS_PATH" "$SUMMARY_PATH"`,
		`"targets":{"ollama-direct"`,
		`"provider":"ollama"`,
		`"require_models_available":true`,
		`"openclaw-agent"`,
		`"agent":"openclaw"`,
		`"Authorization":"Bearer ${OPENCLAW_GATEWAY_TOKEN}"`,
		`"x-openclaw-agent-id":"main"`,
		`"request_body_overrides":{"chat_template_kwargs":{"enable_thinking":false}}`,
		"target_request_body_overrides",
		"deep_merge_json_object",
		`"max_tokens": 32`,
		"request_body_override_applied",
		"Started AIPerf %s proxy",
		"read_state_env_file",
		"OPENCLAW_GATEWAY_TOKEN",
		"start_header_proxy",
		"header_proxy_timeout_seconds",
		"model_availability_error",
		"skipped_targets",
		"probe_chat_completion",
		"chat-completion-probe.json",
		"openai_object_present",
		"chat_probes",
		"probe_direct_backend_for_target",
		"direct_backend_probes",
		"direct_backend_isolation_target",
		"non_streaming_isolation_target",
		"expand_isolation_targets",
		"benchmark_role",
		"isolation_type",
		"primary_target",
		"header-proxy.jsonl",
		"AIPerf proxy diagnostics",
		"request_headers",
		"diagnostic_headers",
		"upstream_request_headers",
		"upstream_response_headers",
		"response_body_preview",
		"request_body_preview",
		"diagnostic_request_body",
		"diagnostic_request_json",
		`preview["preview"] = "<redacted>"`,
		"sandbox_name and sandbox_name in name.lower()",
		"print_http_diagnostic",
		"AIPerf HTTP diagnostic",
		"warning_only_agent_failure",
		"best_effort_benchmark_failure",
		"if failed_runs and not fail_on_benchmark_error:",
		`status = "warning" if not fail_on_benchmark_error else "failed"`,
		"AIPerf benchmark failures are being treated as best-effort",
		"Primary agent AIPerf benchmark failed",
		"continuing without hard failure",
		"missing_direct_provider_target_warnings",
		"AIPerf target contract missing direct %s provider benchmark",
		"target_execution_order",
		"benchmark_status",
		"hard_failure",
	} {
		assert.Assert(t, strings.Contains(script, needle), needle)
	}
}

func TestBuildBenchmarkScriptContainsAIPerfMatrixAndNormalizer(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:                  "~/state",
			ArtifactDir:               "~/state/aiperf/raw",
			Runner:                    "docker",
			ContainerImage:            "nvcr.io/nvidia/ai-dynamo/aiperf:0.8.0",
			ContainerArgs:             []string{"--name", "dante-aiperf-test"},
			NGCAPIKey:                 "ngc-secret",
			AIPerfBinary:              "/usr/local/bin/aiperf",
			AIPerfPackage:             "aiperf==0.8.0",
			AIPerfVenv:                "~/state/aiperf/venv",
			Runtime:                   "nim",
			OpenAIBaseURL:             "http://127.0.0.1:8000/v1",
			Models:                    []string{"meta/llama-3.1-8b-instruct"},
			Concurrency:               []int{1, 2},
			InputTokens:               []int{200, 1000},
			OutputTokens:              []int{128},
			RequestCount:              10,
			HeaderProxyTimeoutSeconds: 180,
			Tokenizer:                 "meta-llama/Llama-3.1-8B-Instruct",
			Tokenizers: map[string]string{
				"meta/llama-3.1-8b-instruct": "hugging-quants/Meta-Llama-3.1-8B-Instruct-AWQ-INT4",
			},
			Streaming: boolPtr(true),
			ExtraArgs: []string{"--ignore-eos"},
		},
	}

	script := task.buildBenchmarkScript()

	checks := map[string][]string{
		"config": {
			`"aiperf_binary":"/usr/local/bin/aiperf"`,
			`"install_if_missing":false`,
			`"aiperf_package":"aiperf==0.8.0"`,
			`"aiperf_venv":"~/state/aiperf/venv"`,
			`"runtime":"nim"`,
			`"openai_base_url":"http://127.0.0.1:8000/v1"`,
			`"concurrency":[1,2]`,
			`"input_tokens":[200,1000]`,
			`"output_tokens":[128]`,
			`"header_proxy_timeout_seconds":180`,
			`"tokenizer":"meta-llama/Llama-3.1-8B-Instruct"`,
			`"tokenizers":{"meta/llama-3.1-8b-instruct":"hugging-quants/Meta-Llama-3.1-8B-Instruct-AWQ-INT4"}`,
			`"extra_args":["--ignore-eos"]`,
			`"run_isolation_benchmarks":true`,
			`"warn_only_agent_failures_with_isolation":true`,
			"export AIPERF_CONFIG_JSON AIPERF_STATE_DIR ARTIFACT_DIR METRICS_PATH SUMMARY_PATH",
		},
		"docker runner": {
			`"runner":"docker"`,
			`"container_image":"nvcr.io/nvidia/ai-dynamo/aiperf:0.8.0"`,
			`"container_args":["--name","dante-aiperf-test"]`,
			"NGC_API_KEY_VALUE=${NGC_API_KEY_VALUE:-}",
			"transient AIPerf container itself",
			`"--network", "host"`,
			"prepare_docker_runner",
			"docker_login_nvcr",
			"run_runner_attempt_with_retries",
			`"pull aiperf container image"`,
			"resolve_platform_manifest_image",
			`"inspect aiperf container manifest"`,
			`"pull aiperf container image platform digest"`,
			"retrying in %ss",
			`"--password-stdin"`,
			`"run",`,
			"cleanup_docker_container",
			"Cleaning up AIPerf Docker container",
			"docker_container_name",
			"Using AIPerf Docker image",
		},
		"streaming and diagnostics": {
			"stream_subprocess_output",
			"select.select([fd], [], [], wait_seconds)",
			"AIPerf Docker container stdout/stderr",
			"output_path.write_text(text, encoding=\"utf-8\")",
			"AIPerf benchmark failures: %s",
			"AIPerf failed: %s",
			"AIPerf metrics summary",
		},
		"normalizer": {
			`"profile_export_aiperf.json"`,
			`"data") or []`,
			`"ttft_p50"`,
			`"tokens_per_second_per_user"`,
			"profile_failure_summary",
			"AIPerf export contains no successful requests",
			"normalize_profile(profile, runtime, model, concurrency, input_tokens, output_tokens, artifact_dir, export_path, gpu, request_count)",
			"profile_success_count(profile, expected_request_count)",
			`profile_top_level_number(profile, ["request_count"])`,
			`"successful_requests"`,
			`"failed_requests"`,
			"AIPerf profile completed with %.0f successful requests and %.0f request errors",
			"run_completed(run)",
			"One or more AIPerf cells completed with request errors",
			"compact_profile_error_summary",
		},
	}
	for name, needles := range checks {
		t.Run(name, func(t *testing.T) {
			for _, needle := range needles {
				assert.Assert(t, strings.Contains(script, needle), needle)
			}
		})
	}

	t.Run("secret handling", func(t *testing.T) {
		assert.Assert(t, !strings.Contains(script, "ngc-secret"))
		assert.Assert(t, strings.Contains(script, "NGC_API_KEY_VALUE"))
	})
}

func TestWorkflowRunsProvisionBeforeIgnoresRuntimeDeployTasks(t *testing.T) {
	task := Task{
		workflowConf: tasks.WorkflowConfig{
			WorkflowName: "benchmark",
			Workflows: tasks.WorkflowMap{
				"benchmark": {
					{Name: "deploy-ollama"},
					{Name: TaskName},
				},
			},
		},
	}

	assert.Equal(t, task.workflowRunsProvisionBefore(TaskName), false)

	task.workflowConf.Workflows["benchmark"] = []tasks.TaskInvocation{
		{Name: "provision-nemoclaw-vm"},
		{Name: "deploy-ollama"},
		{Name: TaskName},
	}

	assert.Equal(t, task.workflowRunsProvisionBefore(TaskName), true)
}

func TestBuildDetachedLauncherScriptWrapsBenchmarkWithoutLeakingSecret(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir:    "~/state",
			ArtifactDir: "~/state/aiperf/raw",
			Runner:      "docker",
			NGCAPIKey:   "super-secret-ngc-key",
			Targets: map[string]types.TargetConfig{
				"ollama-direct": {
					Group:    "direct",
					Provider: "ollama",
					BaseURL:  "http://127.0.0.1:11434/v1",
					Models:   []string{"gpt-oss:20b"},
				},
			},
		},
	}

	benchmark := task.buildBenchmarkScript()
	launcher := task.buildDetachedLauncherScript(benchmark)

	for _, needle := range []string{
		"setsid bash",
		"run.sh",
		"run.exit",
		"run.pid",
		"base64 -d",
		"disown",
		"echo \\$\\$ >",
		"NGC_API_KEY_VALUE=${NGC_API_KEY_VALUE:-}",
	} {
		assert.Assert(t, strings.Contains(launcher, needle), needle)
	}

	// The secret must never be embedded in the launcher or the on-disk script;
	// it is only ever passed through the inherited process environment.
	assert.Assert(t, !strings.Contains(launcher, "super-secret-ngc-key"))

	// The benchmark body must be recoverable from the embedded base64 payload so
	// the detached run executes the exact same script as the foreground path.
	encoded := base64.StdEncoding.EncodeToString([]byte(benchmark))
	assert.Assert(t, strings.Contains(launcher, encoded))
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	assert.NilError(t, err)
	assert.Equal(t, string(decoded), benchmark)
}

// TestPollPrologueMatchesLauncherPathResolution guards the bug that made a
// finished benchmark poll forever: the launcher resolved its sentinel paths with
// expand_path (expanding a leading "~"), while the poll loop shell-quoted a
// literal "~/..." path that the remote shell never expanded. The poller then
// tailed a non-existent file and never saw run.exit, so it timed out after hours
// even though the run had completed. Both sides must now share the exact same
// expand_path snippet and sentinel derivation.
func TestPollPrologueMatchesLauncherPathResolution(t *testing.T) {
	task := Task{
		conf: types.Config{
			StateDir: "~/state",
		},
	}

	launcher := task.buildDetachedLauncherScript("echo hi")
	prologue := remotePollPrologue(task.conf.StateDir)

	// Both must embed the shared expand_path function verbatim so the remote
	// shell performs identical tilde expansion for launch and for polling.
	assert.Assert(t, strings.Contains(launcher, remoteExpandPathFunc), "launcher uses shared expand_path")
	assert.Assert(t, strings.Contains(prologue, remoteExpandPathFunc), "prologue uses shared expand_path")

	// Both must resolve STATE_DIR through expand_path with the same fallback and
	// derive the same sentinel variables, so the poller looks at the exact files
	// the launcher wrote.
	for _, needle := range []string{
		`STATE_DIR="$(expand_path "$STATE_DIR" "$HOME/.dante/nemoclaw")"`,
		`AIPERF_STATE_DIR="$STATE_DIR/aiperf"`,
		`RUN_LOG="$AIPERF_STATE_DIR/run.log"`,
		`RUN_EXIT="$AIPERF_STATE_DIR/run.exit"`,
		`RUN_PID="$AIPERF_STATE_DIR/run.pid"`,
	} {
		assert.Assert(t, strings.Contains(launcher, needle), "launcher: "+needle)
		assert.Assert(t, strings.Contains(prologue, needle), "prologue: "+needle)
	}
}

func boolPtr(value bool) *bool {
	return &value
}
