// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_vllm

// Result captures the vLLM endpoint information emitted after a successful
// host deploy so later tasks and operators can configure OpenClaw providers.
type Result struct {
	Hostname              string         `yaml:"hostname"`
	User                  string         `yaml:"user"`
	Image                 string         `yaml:"image"`
	ContainerName         string         `yaml:"container_name"`
	CacheVolumeName       string         `yaml:"cache_volume_name"`
	ListenHost            string         `yaml:"listen_host"`
	Port                  int            `yaml:"port"`
	OpenAIBaseURL         string         `yaml:"openai_base_url"`
	UseGPUs               bool           `yaml:"use_gpus"`
	UseHostIPC            bool           `yaml:"use_host_ipc"`
	StartupTimeoutSeconds int            `yaml:"startup_timeout_seconds"`
	VLLMArgs              map[string]any `yaml:"vllm_args"`
	ExtraArgs             []string       `yaml:"extra_args"`
	SmokeTested           bool           `yaml:"smoke_tested"`
	Metrics               string         `yaml:"metrics"`
}

// Config contains the host-side vLLM deploy controls for a NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed vLLM deploy state and logs"`

	Image                 string         `yaml:"image" default:"vllm/vllm-openai:latest" helptext:"vLLM OpenAI-compatible server container image to pull and run"`
	ContainerName         string         `yaml:"container_name" default:"vllm" helptext:"Docker container name used for the vLLM service"`
	CacheVolumeName       string         `yaml:"cache_volume_name" default:"vllm-huggingface" helptext:"Docker volume mounted at /root/.cache/huggingface to persist model downloads"`
	ListenHost            string         `yaml:"listen_host" default:"0.0.0.0" helptext:"Host interface used for the Docker port publish"`
	Port                  int            `yaml:"port" default:"8000" helptext:"Host TCP port published to the vLLM OpenAI-compatible API port inside the container"`
	StartupTimeoutSeconds int            `yaml:"startup_timeout_seconds" default:"900" helptext:"Seconds to wait for the vLLM /health endpoint after starting the container"`
	VLLMArgs              map[string]any `yaml:"vllm_args" helptext:"Provider-native vLLM CLI arguments rendered opaquely as --key value pairs. Keys may use snake_case or kebab-case; true renders as a flag, false and empty values are omitted"`
	ExtraArgs             []string       `yaml:"extra_args" helptext:"Additional arguments appended to the vLLM server command after generated arguments"`

	HuggingFaceHubToken string `yaml:"-" envconfig:"hugging_face_hub_token" envalias:"HF_TOKEN,HUGGING_FACE_HUB_TOKEN" helptext:"Optional Hugging Face token passed to the vLLM container for gated model downloads" secret:"true"`

	UseGPUs    *bool `yaml:"use_gpus" default:"true" helptext:"If true, validate NVIDIA container runtime support and run the container with --gpus=all"`
	UseHostIPC *bool `yaml:"use_host_ipc" default:"true" helptext:"If true, run the container with --ipc=host, which vLLM recommends for GPU serving"`
	PullImage  *bool `yaml:"pull_image" default:"true" helptext:"If true, docker pull the configured image before starting the container"`

	SmokeTestInference *bool  `yaml:"smoke_test_inference" default:"true" helptext:"If true, run a warning-only OpenAI-compatible /v1/chat/completions request against the served model after the vLLM health endpoint is ready"`
	SmokeTestPrompt    string `yaml:"smoke_test_prompt" default:"Reply with OK." helptext:"Prompt used for the vLLM inference smoke test"`
}
