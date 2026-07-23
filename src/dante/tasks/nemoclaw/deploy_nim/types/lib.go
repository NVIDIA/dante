// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nim

// Result captures the NIM endpoint information emitted after a successful
// host deploy so later tasks and operators can configure OpenClaw providers.
type Result struct {
	Hostname              string            `yaml:"hostname"`
	User                  string            `yaml:"user"`
	Image                 string            `yaml:"image"`
	ModelName             string            `yaml:"model_name"`
	ContainerName         string            `yaml:"container_name"`
	CacheVolumeName       string            `yaml:"cache_volume_name"`
	CachePath             string            `yaml:"cache_path"`
	ListenHost            string            `yaml:"listen_host"`
	Port                  int               `yaml:"port"`
	OpenAIBaseURL         string            `yaml:"openai_base_url"`
	UseGPUs               bool              `yaml:"use_gpus"`
	UseHostIPC            bool              `yaml:"use_host_ipc"`
	ShmSize               string            `yaml:"shm_size"`
	StartupTimeoutSeconds int               `yaml:"startup_timeout_seconds"`
	NIMArgs               map[string]any    `yaml:"nim_args"`
	ExtraArgs             []string          `yaml:"extra_args"`
	ContainerEnv          map[string]string `yaml:"container_env"`
	SmokeTested           bool              `yaml:"smoke_tested"`
	Metrics               string            `yaml:"metrics"`
}

// Config contains the host-side NIM deploy controls for a NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed NIM deploy state and logs"`

	Image                 string            `yaml:"image" helptext:"Required NVIDIA NIM OpenAI-compatible container image to pull and run. Set this explicitly in the workspace for the target hardware and CPU architecture"`
	ModelName             string            `yaml:"model_name" helptext:"Required model identifier to report to downstream tasks and use for smoke tests when /v1/models discovery is unavailable. Keep it aligned with the selected NIM image"`
	ContainerName         string            `yaml:"container_name" default:"nim" helptext:"Docker container name used for the NIM service"`
	CacheVolumeName       string            `yaml:"cache_volume_name" default:"nim-cache" helptext:"Docker volume mounted at cache_path to persist NIM model downloads"`
	CachePath             string            `yaml:"cache_path" default:"/opt/nim/.cache" helptext:"Container path used by NIM for model cache data"`
	ListenHost            string            `yaml:"listen_host" default:"0.0.0.0" helptext:"Host interface used for the Docker port publish. Use 127.0.0.1 for localhost-only, multi-tenant, or public-facing deployments that do not need OpenShell sandbox reachability"`
	Port                  int               `yaml:"port" default:"8000" helptext:"Host TCP port published to the NIM OpenAI-compatible API port inside the container"`
	StartupTimeoutSeconds int               `yaml:"startup_timeout_seconds" default:"3600" helptext:"Seconds to wait for the NIM OpenAI-compatible API after starting the container"`
	NIMArgs               map[string]any    `yaml:"nim_args" helptext:"Provider-native NIM CLI arguments rendered opaquely as --key value pairs. Keys may use snake_case or kebab-case; true renders as a flag, false and empty values are omitted"`
	ExtraArgs             []string          `yaml:"extra_args" helptext:"Additional arguments appended to the NIM container command after generated arguments"`
	ContainerEnv          map[string]string `yaml:"container_env" helptext:"Additional non-secret environment variables passed to the NIM Docker container"`

	NGCAPIKey           string `yaml:"-" envconfig:"ngc_api_key" envalias:"NGC_API_KEY,NVIDIA_API_KEY" helptext:"Optional NGC API key used for nvcr.io docker login and passed to the NIM container" secret:"true"`
	HuggingFaceHubToken string `yaml:"-" envconfig:"hugging_face_hub_token" envalias:"HF_TOKEN,HUGGING_FACE_HUB_TOKEN" helptext:"Optional Hugging Face token passed to the NIM container when the selected NIM image requires gated Hugging Face downloads" secret:"true"`
	NIMModelName        string `yaml:"nim_model_name" helptext:"Optional NIM_MODEL_NAME environment variable for NIM images that select a model at runtime"`
	NIMServedModelName  string `yaml:"nim_served_model_name" helptext:"Optional NIM_SERVED_MODEL_NAME environment variable for NIM images that expose a custom served model name"`

	UseGPUs    *bool  `yaml:"use_gpus" default:"true" helptext:"If true, validate NVIDIA container runtime support and run the container with --gpus=all"`
	UseHostIPC *bool  `yaml:"use_host_ipc" default:"false" helptext:"If true, run the container with --ipc=host instead of relying on shm_size"`
	ShmSize    string `yaml:"shm_size" default:"16g" helptext:"Docker --shm-size value used for NIM serving when use_host_ipc is false"`
	PullImage  *bool  `yaml:"pull_image" default:"true" helptext:"If true, docker pull the configured image before starting the container"`

	SmokeTestInference *bool  `yaml:"smoke_test_inference" default:"true" helptext:"If true, run a warning-only OpenAI-compatible /v1/chat/completions request against the served model after the NIM health endpoint is ready"`
	SmokeTestPrompt    string `yaml:"smoke_test_prompt" default:"Reply with OK." helptext:"Prompt used for the NIM inference smoke test"`
}
