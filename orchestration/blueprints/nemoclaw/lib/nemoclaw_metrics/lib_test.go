// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nemoclawmetrics

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"gotest.tools/v3/assert"
)

func TestPublishJSONPublishesScalarsToStatsProvider(t *testing.T) {
	stats.ResetProvider()
	defer stats.ResetProvider()
	resetOccurrencesForTest()
	defer resetOccurrencesForTest()

	err := PublishJSON("deploy-vllm", []byte(`{
		"status": "success",
		"duration_ms": 123,
		"openclaw_token_extracted": true,
		"provider_args": {
			"hash": "abc",
			"raw": {
				"api_key": "secret-value",
				"max_model_len": 4096
			}
		}
	}`))
	assert.NilError(t, err)

	exported, err := stats.Export(context.Background())
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(exported, "nemoclaw_deploy_vllm_duration_ms"))
	assert.Assert(t, strings.Contains(exported, "nemoclaw_deploy_vllm_provider_args_raw_max_model_len"))
	assert.Assert(t, strings.Contains(exported, "nemoclaw_deploy_vllm_openclaw_token_extracted"))
	assert.Assert(t, strings.Contains(exported, "redacted"))
	assert.Assert(t, !strings.Contains(exported, "secret-value"))
}

func TestRepeatedTaskMetricsUseSeparateOccurrences(t *testing.T) {
	stats.ResetProvider()
	defer stats.ResetProvider()
	resetOccurrencesForTest()
	defer resetOccurrencesForTest()

	PublishTaskState("deploy-nemoclaw", TaskState{
		State:        "running",
		Attempt:      1,
		StartedAt:    time.UnixMilli(1000),
		WorkflowName: "deploy-all-nemoclaw",
	})
	err := PublishJSON("deploy-nemoclaw", []byte(`{
		"status": "success",
		"inference": {
			"selected_provider": "ollama"
		}
	}`))
	assert.NilError(t, err)
	PublishTaskState("deploy-nemoclaw", TaskState{
		State:        "success",
		Status:       "success",
		Attempt:      1,
		StartedAt:    time.UnixMilli(1000),
		Duration:     time.Second,
		WorkflowName: "deploy-all-nemoclaw",
	})

	PublishTaskState("deploy-nemoclaw", TaskState{
		State:        "running",
		Attempt:      1,
		StartedAt:    time.UnixMilli(2000),
		WorkflowName: "deploy-all-nemoclaw",
	})
	err = PublishJSON("deploy-nemoclaw", []byte(`{
		"status": "success",
		"inference": {
			"selected_provider": "vllm"
		}
	}`))
	assert.NilError(t, err)
	PublishTaskState("deploy-nemoclaw", TaskState{
		State:        "success",
		Status:       "success",
		Attempt:      1,
		StartedAt:    time.UnixMilli(2000),
		Duration:     2 * time.Second,
		WorkflowName: "deploy-all-nemoclaw",
	})

	exported, err := stats.Export(context.Background())
	assert.NilError(t, err)

	var metrics []struct {
		Name       string         `json:"name"`
		Attributes map[string]any `json:"attributes"`
	}
	err = json.Unmarshal([]byte(exported), &metrics)
	assert.NilError(t, err)

	providerOccurrences := map[string]float64{}
	for _, metric := range metrics {
		if metric.Name != "nemoclaw_deploy_nemoclaw_inference_selected_provider_info" {
			continue
		}
		provider, _ := metric.Attributes["value"].(string)
		occurrence, _ := metric.Attributes["task_occurrence"].(float64)
		providerOccurrences[provider] = occurrence
	}

	assert.Equal(t, providerOccurrences["ollama"], float64(1))
	assert.Equal(t, providerOccurrences["vllm"], float64(2))
}

func TestTaskLifecyclePublishesOnlyNemoClawTasks(t *testing.T) {
	stats.ResetProvider()
	defer stats.ResetProvider()
	resetOccurrencesForTest()
	defer resetOccurrencesForTest()

	tasklifecycle.Publish("deploy-openshell", tasklifecycle.State{
		State:        "running",
		Attempt:      2,
		StartedAt:    time.UnixMilli(1234),
		WorkflowName: "deploy-nemoclaw",
	})
	tasklifecycle.Publish("deploy-k8s", tasklifecycle.State{
		State: "running",
	})

	exported, err := stats.Export(context.Background())
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(exported, "nemoclaw_deploy_openshell_dante_task_state_info"))
	assert.Assert(t, strings.Contains(exported, "deploy-nemoclaw"))
	assert.Assert(t, strings.Contains(exported, "nemoclaw_deploy_openshell_dante_attempt"))
	assert.Assert(t, !strings.Contains(exported, "deploy-k8s"))
	assert.Assert(t, IsTask("deploy-nemohermes"))
	assert.Assert(t, IsTask("destroy-nemohermes"))
}

func TestNonNemoClawLifecycleDoesNotCreateStats(t *testing.T) {
	stats.ResetProvider()
	defer stats.ResetProvider()
	resetOccurrencesForTest()
	defer resetOccurrencesForTest()

	tasklifecycle.Publish("deploy-k8s", tasklifecycle.State{
		State:        "running",
		Attempt:      1,
		StartedAt:    time.UnixMilli(5678),
		WorkflowName: "deploy-cluster",
	})

	exported, err := stats.Export(context.Background())
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(exported, "nemoclaw_"))
	assert.Assert(t, !strings.Contains(exported, "deploy-k8s"))
	assert.Assert(t, !strings.Contains(exported, "deploy-cluster"))
}

func TestRemoteReadCommandUsesExpandedAndFallbackMetricsPaths(t *testing.T) {
	command := RemoteReadCommand("~/.dante/nemoclaw/nim/metrics.json")

	assert.Assert(t, strings.Contains(command, "metrics_path='~/.dante/nemoclaw/nim/metrics.json'"))
	assert.Assert(t, strings.Contains(command, "relative_suffix='nim/metrics.json'"))
	assert.Assert(t, strings.Contains(command, `expanded_metrics_path="$(expand_remote_path "$metrics_path")"`))
	assert.Assert(t, strings.Contains(command, `"$HOME/.dante/nemoclaw/$relative_suffix"`))
	assert.Assert(t, strings.Contains(command, `"/home/$remote_user/.dante/nemoclaw/$relative_suffix"`))
	assert.Assert(t, strings.Contains(command, `sudo -n cat "$candidate"`))
	assert.Assert(t, strings.Contains(command, "metrics file not found or not readable"))
	assert.Assert(t, strings.Contains(command, "exit 1"))
}

func TestIsSensitivePathDoesNotRedactTokenRateMetrics(t *testing.T) {
	assert.Assert(t, !isSensitivePath("tokens_per_second"))
	assert.Assert(t, !isSensitivePath("tokens_per_second_per_user"))
	assert.Assert(t, !isSensitivePath("tokensPerSecond"))
	assert.Assert(t, !isSensitivePath("tokensPerSecondPerUser"))
	assert.Assert(t, isSensitivePath("access_token"))
	assert.Assert(t, isSensitivePath("accessToken"))
	assert.Assert(t, isSensitivePath("provider.api_key"))
	assert.Assert(t, isSensitivePath("providerApiKey"))
	assert.Assert(t, isSensitivePath("aws_session_token"))
	assert.Assert(t, isSensitivePath("awsSessionToken"))
	assert.Assert(t, isSensitivePath("clientSecret"))
}
