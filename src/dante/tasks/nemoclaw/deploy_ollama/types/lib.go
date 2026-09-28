// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ollama

// Result captures the Ollama endpoint information emitted after a successful
// host deploy so later tasks and operators can configure OpenClaw providers.
type Result struct {
	Hostname      string         `yaml:"hostname"`
	User          string         `yaml:"user"`
	Image         string         `yaml:"image"`
	ContainerName string         `yaml:"container_name"`
	VolumeName    string         `yaml:"volume_name"`
	ListenHost    string         `yaml:"listen_host"`
	Port          int            `yaml:"port"`
	NativeBaseURL string         `yaml:"native_base_url"`
	OpenAIBaseURL string         `yaml:"openai_base_url"`
	UseGPUs       bool           `yaml:"use_gpus"`
	OllamaArgs    map[string]any `yaml:"ollama_args"`
	PreloadModels []string       `yaml:"preload_models"`
	SmokeTested   bool           `yaml:"smoke_tested"`
	Metrics       string         `yaml:"metrics"`
}

// Config contains the host-side Ollama deploy controls for a NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed Ollama deploy state and logs"`

	Image         string            `yaml:"image" default:"ollama/ollama:latest" helptext:"Ollama container image to pull and run"`
	ContainerName string            `yaml:"container_name" default:"ollama" helptext:"Docker container name used for the Ollama service"`
	VolumeName    string            `yaml:"volume_name" default:"ollama" helptext:"Docker volume mounted at /root/.ollama to persist Ollama data"`
	ListenHost    string            `yaml:"listen_host" default:"127.0.0.1" helptext:"Host interface used for the Docker port publish"`
	Port          int               `yaml:"port" default:"11434" helptext:"Host TCP port published to the Ollama API port inside the container"`
	OllamaArgs    map[string]any    `yaml:"ollama_args" helptext:"Provider-native Ollama serve CLI arguments rendered opaquely as --key value pairs. Keys may use snake_case or kebab-case; true renders as a flag, false and empty values are omitted"`
	ContainerEnv  map[string]string `yaml:"container_env" helptext:"Environment variables injected into the Ollama container as docker run -e KEY=VALUE pairs, for example OLLAMA_CONTEXT_LENGTH to raise the default model context window"`
	PreloadModels []string          `yaml:"preload_models" helptext:"Ollama model tags to pull inside the running container after startup. Use this when downstream tools must see the model in /api/tags without requiring a host ollama binary"`

	UseGPUs   *bool `yaml:"use_gpus" default:"true" helptext:"If true, validate NVIDIA container runtime support and run the container with --gpus=all"`
	PullImage *bool `yaml:"pull_image" default:"true" helptext:"If true, docker pull the configured image before starting the container"`

	SmokeTestInference *bool  `yaml:"smoke_test_inference" default:"true" helptext:"If true, run a non-streaming Ollama /api/generate request against the first model returned by /api/tags after the container starts. If no local model is available, the check is skipped"`
	SmokeTestPrompt    string `yaml:"smoke_test_prompt" default:"Reply with OK." helptext:"Prompt used for the Ollama inference smoke test"`
}
