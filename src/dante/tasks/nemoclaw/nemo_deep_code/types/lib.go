// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nemo_deep_code

// Result captures the machine-readable artifacts emitted after Dante invokes
// NemoClaw's Deep Code Agent through the dcode CLI inside an OpenShell sandbox.
type Result struct {
	Hostname                  string  `yaml:"hostname"`
	User                      string  `yaml:"user"`
	StateDir                  string  `yaml:"state_dir"`
	ArtifactDir               string  `yaml:"artifact_dir"`
	SandboxName               string  `yaml:"sandbox_name"`
	WorkingDir                string  `yaml:"working_dir"`
	ConfigPath                string  `yaml:"deepagents_config_path"`
	PromptCount               int     `yaml:"prompt_count"`
	TotalRuns                 int     `yaml:"total_runs"`
	SuccessfulRuns            int     `yaml:"successful_runs"`
	FailedRuns                int     `yaml:"failed_runs"`
	Repetitions               int     `yaml:"repetitions"`
	ParallelWorkers           int     `yaml:"parallel_workers"`
	PassRate                  float64 `yaml:"pass_rate"`
	PromptWallClockP50Seconds float64 `yaml:"prompt_wall_clock_p50_seconds"`
	PromptWallClockP90Seconds float64 `yaml:"prompt_wall_clock_p90_seconds"`
	WallClockSeconds          float64 `yaml:"wall_clock_seconds"`
	DcodeAvailable            bool    `yaml:"dcode_available"`
	ConfigPresent             bool    `yaml:"config_present"`
	Metrics                   string  `yaml:"metrics"`
	Summary                   string  `yaml:"summary"`
	FinalReport               string  `yaml:"final_report"`
}

// PromptConfig describes one headless dcode invocation.
type PromptConfig struct {
	Name                string   `yaml:"name" json:"name" helptext:"Stable prompt name used in artifact paths and metrics"`
	Prompt              string   `yaml:"prompt" json:"prompt" helptext:"Prompt passed to dcode -n"`
	WorkingDir          string   `yaml:"working_dir" json:"working_dir" helptext:"Optional sandbox working directory override for this prompt"`
	TimeoutSeconds      int      `yaml:"timeout_seconds" json:"timeout_seconds" default:"0" helptext:"Optional per-prompt timeout override in seconds. A value of 0 uses tasks.validate-nemo-deep-code.timeout_seconds"`
	Repetitions         int      `yaml:"repetitions" json:"repetitions" default:"0" helptext:"Optional per-prompt repetition count. A value of 0 uses tasks.validate-nemo-deep-code.repetitions"`
	ExpectedSubstrings  []string `yaml:"expected_substrings" json:"expected_substrings" helptext:"Substrings that must appear in stdout or stderr for this prompt run to pass"`
	ExpectedRegex       []string `yaml:"expected_regex" json:"expected_regex" helptext:"Regular expressions that must match stdout or stderr for this prompt run to pass"`
	ForbiddenSubstrings []string `yaml:"forbidden_substrings" json:"forbidden_substrings" helptext:"Substrings that must not appear in stdout or stderr for this prompt run to pass"`
	ForbiddenRegex      []string `yaml:"forbidden_regex" json:"forbidden_regex" helptext:"Regular expressions that must not match stdout or stderr for this prompt run to pass"`
}

// FixtureConfig describes an optional sandbox-local fixture copied before
// prompt runs so code workflows can operate on a repeatable repo tree.
type FixtureConfig struct {
	Source           string `yaml:"source" json:"source" helptext:"Sandbox-local fixture directory copied before prompt runs, for example /sandbox/fixtures/deep-code-smoke"`
	Destination      string `yaml:"destination" json:"destination" helptext:"Sandbox-local destination directory or base directory for per-run fixture copies"`
	ResetBetweenRuns *bool  `yaml:"reset_between_runs,omitempty" json:"reset_between_runs,omitempty" default:"true" helptext:"If true, copy the fixture into a fresh per-run directory before each prompt repetition"`
}

// Config contains controls for exercising NemoClaw's Deep Code Agent. The task
// does not install or onboard the agent; deploy-nemoclaw should run earlier with
// agent_name set to langchain-deepagents-code or one of NemoClaw's aliases.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir    string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote NemoClaw state directory used for deploy.env and task metrics"`
	ArtifactDir string `yaml:"artifact_dir" default:"~/.dante/nemoclaw/nemo-deep-code" helptext:"Remote directory where dcode prompts, stdout, stderr, summaries, and final reports are written"`

	SandboxName string `yaml:"sandbox_name" default:"" helptext:"OpenShell/NemoClaw sandbox name. Defaults from validate/deploy results, deploy.env, or nemoclaw"`
	WorkingDir  string `yaml:"working_dir" default:"/sandbox" helptext:"Default working directory inside the sandbox for dcode"`
	ConfigPath  string `yaml:"deepagents_config_path" default:"/sandbox/.deepagents/config.toml" helptext:"Deep Agents Code config path expected inside the sandbox"`

	Prompt  string         `yaml:"prompt" helptext:"Single prompt passed to dcode -n when prompts is empty"`
	Prompts []PromptConfig `yaml:"prompts" helptext:"Headless Deep Code prompts to run"`
	Fixture FixtureConfig  `yaml:"fixture" helptext:"Optional sandbox-local fixture copied before prompt runs"`

	TimeoutSeconds          int   `yaml:"timeout_seconds" default:"600" helptext:"Default per-prompt timeout in seconds"`
	Repetitions             int   `yaml:"repetitions" default:"1" helptext:"Default number of times to run each prompt"`
	ParallelWorkers         int   `yaml:"parallel_workers" default:"1" helptext:"Maximum number of prompt repetitions to run concurrently"`
	FailOnPromptFailure     *bool `yaml:"fail_on_prompt_failure,omitempty" default:"true" helptext:"If true, fail the task when any dcode prompt exits nonzero"`
	RequireDeepAgentsConfig *bool `yaml:"require_deepagents_config,omitempty" default:"true" helptext:"If true, require /sandbox/.deepagents/config.toml before running prompts"`
}
