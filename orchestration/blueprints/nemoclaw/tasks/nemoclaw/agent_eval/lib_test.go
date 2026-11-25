// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package agent_eval

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/agent_eval/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/nemoclaw/validate_nemoclaw/types"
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
	assert.Assert(t, results.AgentEval == nil)
}

func TestApplyDefaults(t *testing.T) {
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
	assert.Equal(t, task.conf.ArtifactDir, "~/.dante/nemoclaw/agent-eval")
	assert.Equal(t, task.conf.Agent, "openclaw")
	assert.Equal(t, task.conf.BaseURL, "http://127.0.0.1:18789/v1")
	assert.Equal(t, task.conf.Model, "openclaw/default")
	assert.Equal(t, task.conf.TimeoutSeconds, 300)
	assert.Equal(t, task.conf.MaxTokens, 512)
	assert.Equal(t, *task.conf.Stream, true)
	assert.Equal(t, *task.conf.FailOnEvalFailure, false)
	assert.DeepEqual(t, task.conf.Headers, map[string]string{
		"Authorization":       "Bearer ${OPENCLAW_GATEWAY_TOKEN}",
		"x-openclaw-agent-id": "main",
	})
	assert.Equal(t, len(task.conf.Scenarios), 1)
	assert.Equal(t, task.conf.Scenarios[0].Name, "agent-eval-smoke")
}

func TestResultEndpointOverridesStaticAgentDefault(t *testing.T) {
	task := Task{conf: types.Config{Agent: "openclaw"}}
	task.applyStaticDefaults()
	task.applyDefaultsFromResults(tasks.WorkflowResults{ValidateNemoclaw: &validate_types.Result{
		OpenClawAPIBaseURL: "http://127.0.0.1:28999/v1",
	}})

	assert.Equal(t, task.conf.BaseURL, "http://127.0.0.1:28999/v1")
}

func TestResultEndpointDoesNotOverrideExplicitBaseURL(t *testing.T) {
	task := Task{conf: types.Config{Agent: "openclaw", BaseURL: "http://explicit.example/v1"}}
	task.applyDefaultsFromResults(tasks.WorkflowResults{ValidateNemoclaw: &validate_types.Result{
		OpenClawAPIBaseURL: "http://127.0.0.1:28999/v1",
	}})

	assert.Equal(t, task.conf.BaseURL, "http://explicit.example/v1")
}

func TestBuildEvalScriptContainsScenarioAndRubric(t *testing.T) {
	prompt := "Summarize provider health using only these facts: provider=vllm endpoint=openclaw model=qwen."
	task := Task{
		conf: types.Config{
			StateDir:    "~/state",
			ArtifactDir: "~/state/agent-eval",
			Agent:       "openclaw",
			BaseURL:     "http://127.0.0.1:18789/v1",
			Model:       "openclaw/default",
			Headers: map[string]string{
				"Authorization":       "Bearer ${OPENCLAW_GATEWAY_TOKEN}",
				"x-openclaw-agent-id": "main",
			},
			RequestBodyOverrides: map[string]any{
				"chat_template_kwargs": map[string]any{
					"enable_thinking": false,
				},
			},
			Scenarios: []types.ScenarioConfig{{
				Name:   "diagnostic-summary",
				Prompt: prompt,
				RequiredFacts: []types.FactCheck{
					{Name: "provider", Pattern: "vllm"},
					{Name: "endpoint", Pattern: "openclaw"},
					{Name: "model", Pattern: "qwen"},
				},
				ForbiddenClaims: []types.FactCheck{
					{Name: "unsupported_claim", Pattern: "internet access"},
				},
			}},
			Stream: boolPtr(true),
		},
	}
	task.applyStaticDefaults()

	script := task.buildEvalScript()

	for _, needle := range []string{
		"AGENT_EVAL_CONFIG_B64",
		"required_facts_found",
		"hallucination_flags",
		"time_to_first_token",
		"tool_call_count",
		"final-report.md",
		"metrics.json",
		"summary.json",
		"sensitive_header_re",
		`"<redacted>" if sensitive_header_re.search(k)`,
		"sandbox_name and sandbox_name in name.lower()",
	} {
		assert.Assert(t, strings.Contains(script, needle), "script missing %q", needle)
	}
	encoded := encodedConfigFromScript(t, script)
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	assert.NilError(t, err)
	var payload map[string]any
	assert.NilError(t, json.Unmarshal(decoded, &payload))
	assert.Equal(t, payload["agent"], "openclaw")
	assert.Assert(t, strings.Contains(string(decoded), "diagnostic-summary"))
	assert.Assert(t, strings.Contains(string(decoded), "chat_template_kwargs"))
	assert.Assert(t, strings.Contains(string(decoded), "enable_thinking"))

	scenarios, ok := payload["scenarios"].([]any)
	assert.Assert(t, ok)
	assert.Equal(t, len(scenarios), 1)
	scenario, ok := scenarios[0].(map[string]any)
	assert.Assert(t, ok)
	assert.Equal(t, scenario["name"], "diagnostic-summary")
	assert.Equal(t, scenario["prompt"], prompt)
	assert.Assert(t, scenario["Prompt"] == nil)
	assert.Assert(t, scenario["RequiredFacts"] == nil)

	requiredFacts, ok := scenario["required_facts"].([]any)
	assert.Assert(t, ok)
	assert.Equal(t, len(requiredFacts), 3)
	firstFact, ok := requiredFacts[0].(map[string]any)
	assert.Assert(t, ok)
	assert.Equal(t, firstFact["name"], "provider")
	assert.Equal(t, firstFact["pattern"], "vllm")
}

func boolPtr(value bool) *bool {
	return &value
}

func encodedConfigFromScript(t *testing.T, script string) string {
	t.Helper()
	for _, line := range strings.Split(script, "\n") {
		if strings.HasPrefix(line, "export AGENT_EVAL_CONFIG_B64='") && strings.HasSuffix(line, "'") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "export AGENT_EVAL_CONFIG_B64='"), "'")
		}
	}
	t.Fatalf("AGENT_EVAL_CONFIG_B64 assignment not found")
	return ""
}
