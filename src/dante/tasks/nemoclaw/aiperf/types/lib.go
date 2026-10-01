// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aiperf

// Result captures the remote AIPerf benchmark artifacts and summary paths
// emitted after a run against one or more OpenAI-compatible runtime endpoints.
type Result struct {
	Hostname        string `yaml:"hostname"`
	User            string `yaml:"user"`
	StateDir        string `yaml:"state_dir"`
	ArtifactDir     string `yaml:"artifact_dir"`
	Runtime         string `yaml:"runtime"`
	OpenAIBaseURL   string `yaml:"openai_base_url"`
	ModelCount      int    `yaml:"model_count"`
	RunCount        int    `yaml:"run_count"`
	SuccessfulRuns  int    `yaml:"successful_runs"`
	FailedRuns      int    `yaml:"failed_runs"`
	Metrics         string `yaml:"metrics"`
	Summary         string `yaml:"summary"`
	ProfileArtifact string `yaml:"profile_artifact"`
}

// TargetConfig describes one OpenAI-compatible endpoint AIPerf can benchmark.
// Use targets when comparing direct provider endpoints with agent endpoints.
type TargetConfig struct {
	Skip *bool `yaml:"skip,omitempty" default:"false" helptext:"If true, skip this AIPerf target"`

	Group    string `yaml:"group" helptext:"Logical grouping for reporting, for example direct or agent"`
	Provider string `yaml:"provider" helptext:"Direct inference provider label, for example ollama, vllm, or nim"`
	Agent    string `yaml:"agent" helptext:"Agent label when benchmarking through OpenClaw or Hermes"`
	BaseURL  string `yaml:"base_url" helptext:"OpenAI-compatible base URL for this target"`

	Models                 []string          `yaml:"models" helptext:"Model identifiers to benchmark for this target. If empty, AIPerf discovers data[0].id from /models"`
	RequireModelsAvailable *bool             `yaml:"require_models_available,omitempty" default:"false" helptext:"If true, skip or fail this target when its configured models are not advertised by /models"`
	EndpointType           string            `yaml:"endpoint_type" helptext:"AIPerf endpoint type override for this target"`
	Tokenizer              string            `yaml:"tokenizer" helptext:"Tokenizer override for this target"`
	Tokenizers             map[string]string `yaml:"tokenizers" helptext:"Per-target tokenizer map layered over tasks.aiperf.tokenizers"`
	Headers                map[string]string `yaml:"headers" helptext:"HTTP headers to inject for this target through a Dante local proxy. Values may reference env or state variables as ${NAME}"`
	RequestBodyOverrides   map[string]any    `yaml:"request_body_overrides" helptext:"JSON object fields to deep-merge into OpenAI-compatible /chat/completions request bodies through Dante's local request proxy. Use this for provider-specific fields that AIPerf cannot express directly, such as chat_template_kwargs.enable_thinking=false for Qwen NIM"`
	ExtraArgs              []string          `yaml:"extra_args" helptext:"Additional raw arguments appended only to this target's aiperf profile command"`
	Streaming              *bool             `yaml:"streaming,omitempty" default:"true" helptext:"If set, overrides tasks.aiperf.streaming for this target"`
}

// Config contains AIPerf benchmark controls for OpenAI-compatible NemoClaw
// runtime endpoints. Matrix fields intentionally remain generic so the task can
// compare Ollama, vLLM, and NIM with the same tokenizer and token settings.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host where AIPerf should run"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir    string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store the normalized AIPerf metrics summary"`
	ArtifactDir string `yaml:"artifact_dir" default:"~/.dante/nemoclaw/aiperf/artifacts" helptext:"Remote directory used to store raw AIPerf profile artifacts for every matrix entry"`

	Runner             string   `yaml:"runner" default:"docker" helptext:"AIPerf execution mode. Use docker for the NGC AIPerf container or local for a host binary"`
	ContainerImage     string   `yaml:"container_image" default:"nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0" helptext:"AIPerf container image used when runner is docker"`
	PullContainerImage *bool    `yaml:"pull_container_image" default:"true" helptext:"Pull the AIPerf container image before running benchmarks"`
	ContainerUseGPUs   *bool    `yaml:"container_use_gpus" default:"true" helptext:"Pass --gpus all to the AIPerf container so GPU telemetry can be collected when available"`
	ContainerArgs      []string `yaml:"container_args" helptext:"Additional raw docker run arguments inserted before the AIPerf container image"`
	NGCAPIKey          string   `yaml:"-" envconfig:"ngc_api_key" envalias:"NGC_API_KEY,NVIDIA_API_KEY" helptext:"Optional NGC API key used for nvcr.io docker login before pulling the AIPerf container" secret:"true"`
	AIPerfBinary       string   `yaml:"aiperf_binary" default:"aiperf" helptext:"AIPerf executable name or absolute path on the remote host when runner is local"`
	InstallIfMissing   *bool    `yaml:"install_if_missing" default:"false" helptext:"When runner is local, install AIPerf into a Dante-managed Python virtual environment if aiperf_binary is not found"`
	AIPerfPackage      string   `yaml:"aiperf_package" default:"aiperf" helptext:"Python package spec installed when runner is local and install_if_missing is true, for example aiperf or aiperf==0.13.0"`
	AIPerfVenv         string   `yaml:"aiperf_venv" default:"~/.dante/nemoclaw/aiperf/venv" helptext:"Remote Python virtual environment path used for Dante-managed local AIPerf installs"`
	Runtime            string   `yaml:"runtime" helptext:"Runtime label used when openai_base_url targets a single endpoint, for example ollama, vllm, or nim"`
	// RuntimeEndpoints lets one task benchmark several already-running runtimes.
	RuntimeEndpoints       map[string]string       `yaml:"runtime_endpoints" helptext:"Map of runtime name to OpenAI-compatible base URL, used to benchmark multiple active runtimes in one matrix"`
	OpenAIBaseURL          string                  `yaml:"openai_base_url" helptext:"OpenAI-compatible base URL for a single runtime endpoint"`
	Targets                map[string]TargetConfig `yaml:"targets" helptext:"Named OpenAI-compatible endpoints to benchmark, including direct provider and OpenClaw or Hermes agent paths"`
	SkipUnreachableTargets *bool                   `yaml:"skip_unreachable_targets,omitempty" default:"false" helptext:"If true, skip unreachable or model-mismatched targets as long as at least one target benchmarks successfully"`

	Models       []string `yaml:"models" helptext:"Model identifiers to benchmark. Set this explicitly so task-level retry uses the intended model. If empty, the task discovers data[0].id from /models for each endpoint"`
	Runtimes     []string `yaml:"runtimes" helptext:"Runtime labels to benchmark. If empty, the task uses runtime or runtime_endpoints keys"`
	Concurrency  []int    `yaml:"concurrency" helptext:"Concurrent request counts to benchmark"`
	InputTokens  []int    `yaml:"input_tokens" helptext:"Synthetic input token means to pass to AIPerf"`
	OutputTokens []int    `yaml:"output_tokens" helptext:"Synthetic output token means to pass to AIPerf"`

	RequestCount              int `yaml:"request_count" default:"20" helptext:"Number of requests AIPerf should send for each matrix entry"`
	WarmupRequests            int `yaml:"warmup_requests" default:"0" helptext:"Number of requests for the initial AIPerf warmup run. Set to 0 to skip warmup for short smoke benchmarks"`
	TimeoutSeconds            int `yaml:"timeout_seconds" default:"3600" helptext:"Per-profile AIPerf command timeout in seconds"`
	EndpointTimeoutSeconds    int `yaml:"endpoint_timeout_seconds" default:"300" helptext:"Seconds to wait for each OpenAI-compatible /models endpoint before benchmarking"`
	HeaderProxyTimeoutSeconds int `yaml:"header_proxy_timeout_seconds" default:"300" helptext:"Per-request timeout in seconds for Dante's header-injection proxy used by targets with headers"`

	EndpointType string            `yaml:"endpoint_type" default:"chat" helptext:"AIPerf endpoint type, normally chat for OpenAI-compatible chat/completions servers"`
	Tokenizer    string            `yaml:"tokenizer" helptext:"Tokenizer identifier passed to every AIPerf run. Leave empty to use tokenizers or Dante's known model defaults before falling back to the model name"`
	Tokenizers   map[string]string `yaml:"tokenizers" helptext:"Optional per-model or per-runtime tokenizer map. Keys may be model ids, runtime names, or runtime/model pairs"`
	UI           string            `yaml:"ui" default:"none" helptext:"AIPerf UI mode. Use none for unattended Dante runs"`
	ExtraArgs    []string          `yaml:"extra_args" helptext:"Additional raw arguments appended to each AIPerf profile command"`

	Streaming            *bool `yaml:"streaming" default:"true" helptext:"If true, pass --streaming to AIPerf"`
	FailOnBenchmarkError *bool `yaml:"fail_on_benchmark_error" default:"false" helptext:"If true, fail the task when any matrix entry fails. When false, benchmark failures are best-effort: they are recorded as warnings and the workflow continues"`

	RunIsolationBenchmarks             *bool `yaml:"run_isolation_benchmarks" default:"true" helptext:"If true, automatically add direct-backend and non-streaming comparison benchmarks for agent targets such as OpenClaw and Hermes when the backend endpoint can be inferred from NemoClaw state"`
	WarnOnlyAgentFailuresWithIsolation *bool `yaml:"warn_only_agent_failures_with_isolation" default:"true" helptext:"If true, treat failed primary agent benchmarks as warning-only when at least one isolation benchmark succeeds, so workflows continue while still reporting a visible benchmark warning"`

	ReconnectResume *bool `yaml:"reconnect_resume" default:"true" helptext:"Run the benchmark matrix detached on the remote host and poll for completion, reconnecting the SSH/SSM tunnel if it drops mid-run instead of failing the task. On by default because it is strictly more resilient than the foreground path and preserves the same failure semantics; set to false only to force the simpler foreground session (e.g. when debugging the detached launcher itself)"`
}
