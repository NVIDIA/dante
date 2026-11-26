// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package agent_eval

// Result captures the machine-readable agent efficacy artifacts emitted after
// one or more scenario prompts are executed against an OpenAI-compatible agent
// or direct provider endpoint.
type Result struct {
	Hostname         string  `yaml:"hostname"`
	User             string  `yaml:"user"`
	StateDir         string  `yaml:"state_dir"`
	ArtifactDir      string  `yaml:"artifact_dir"`
	Agent            string  `yaml:"agent"`
	BaseURL          string  `yaml:"base_url"`
	Model            string  `yaml:"model"`
	ScenarioCount    int     `yaml:"scenario_count"`
	SuccessfulRuns   int     `yaml:"successful_runs"`
	FailedRuns       int     `yaml:"failed_runs"`
	QualityScore     float64 `yaml:"quality_score"`
	WallClockSeconds float64 `yaml:"wall_clock_seconds"`
	Metrics          string  `yaml:"metrics"`
	Summary          string  `yaml:"summary"`
	FinalReport      string  `yaml:"final_report"`
}

// FactCheck describes a deterministic response check. If regex is false, the
// pattern is matched as a case-insensitive substring.
type FactCheck struct {
	Name    string `yaml:"name" json:"name" helptext:"Stable fact or hallucination label used in result metrics"`
	Pattern string `yaml:"pattern" json:"pattern" helptext:"Substring or regular expression to look for in the final assistant answer"`
	Regex   *bool  `yaml:"regex,omitempty" json:"regex,omitempty" default:"false" helptext:"If true, treat pattern as a regular expression"`
}

// ScenarioConfig describes one real-world agent task and deterministic rubric.
// A scenario is intentionally model-agnostic: DANTE measures the response and
// scores it with configured required facts and forbidden claims.
type ScenarioConfig struct {
	Name         string `yaml:"name" json:"name" helptext:"Stable scenario name used in artifact paths and metrics"`
	Description  string `yaml:"description" json:"description" helptext:"Short human-readable scenario description"`
	SystemPrompt string `yaml:"system_prompt" json:"system_prompt" helptext:"Optional system prompt prepended to this scenario"`
	Prompt       string `yaml:"prompt" json:"prompt" helptext:"User prompt sent to the configured endpoint"`
	Model        string `yaml:"model" json:"model" helptext:"Optional model override for this scenario"`

	RequiredFacts        []FactCheck    `yaml:"required_facts" json:"required_facts" helptext:"Facts that must appear in the final answer for the scenario to pass"`
	ForbiddenClaims      []FactCheck    `yaml:"forbidden_claims" json:"forbidden_claims" helptext:"Claims that must not appear in the final answer; matches are reported as hallucination_flags"`
	RequestBodyOverrides map[string]any `yaml:"request_body_overrides" json:"request_body_overrides" helptext:"Scenario-level JSON object fields deep-merged into the chat/completions payload"`

	MaxTokens int `yaml:"max_tokens" json:"max_tokens" default:"0" helptext:"Optional max_tokens override for this scenario. A value of 0 uses tasks.agent-eval.max_tokens"`
}

// Config contains controls for endpoint-level task-efficacy evaluation. It is
// complementary to AIPerf: AIPerf measures synthetic throughput and latency,
// while agent-eval runs deterministic scenarios and scores answer quality.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host where the endpoint is reachable"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir    string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote NemoClaw state directory used for validate.env and metrics"`
	ArtifactDir string `yaml:"artifact_dir" default:"~/.dante/nemoclaw/agent-eval" helptext:"Remote directory where scenario requests, responses, summaries, and final reports are written"`

	Agent                string            `yaml:"agent" default:"openclaw" helptext:"Endpoint role label. Use openclaw, hermes, or direct"`
	BaseURL              string            `yaml:"base_url" helptext:"OpenAI-compatible base URL. Defaults to the active agent endpoint when omitted"`
	Model                string            `yaml:"model" helptext:"Model id to send in chat/completions. Defaults to openclaw/default for OpenClaw"`
	Headers              map[string]string `yaml:"headers" helptext:"HTTP headers sent to the endpoint. Values may reference remote state or environment variables as ${NAME}"`
	RequestBodyOverrides map[string]any    `yaml:"request_body_overrides" helptext:"JSON object fields deep-merged into every chat/completions payload"`

	Scenarios []ScenarioConfig `yaml:"scenarios" helptext:"Scenario prompts and deterministic rubric checks to execute"`

	Stream            *bool   `yaml:"stream,omitempty" default:"true" helptext:"If true, request a streaming response and measure time_to_first_token"`
	FailOnEvalFailure *bool   `yaml:"fail_on_eval_failure,omitempty" default:"false" helptext:"If true, fail the task when any scenario fails its rubric"`
	TimeoutSeconds    int     `yaml:"timeout_seconds" default:"300" helptext:"Per-scenario HTTP timeout in seconds"`
	MaxTokens         int     `yaml:"max_tokens" default:"512" helptext:"Default max_tokens sent to the endpoint"`
	Temperature       float64 `yaml:"temperature" default:"0" helptext:"Sampling temperature sent to the endpoint"`
}
