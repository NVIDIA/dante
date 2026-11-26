// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_qwen

import qwentypes "github.com/nvidia/dante/src/dante/pkg/qwen/types"

type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir       string `yaml:"state_dir" default:"/var/tmp/dante-qwen" helptext:"Canonical lifecycle directory on the SSH host"`
	Instance       string `yaml:"instance" default:"dante-qwen" helptext:"Name and ownership identity for the Qwen container and Kubernetes resources"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"7200" helptext:"Overall remote operation deadline in seconds"`
	Image          string `yaml:"image" default:"vllm/vllm-openai@sha256:8a69ffad015f138d7170c4ddc429e230a3bc1c1719f67e14324749df200a4b90" helptext:"Pinned vLLM runtime image"`
	Model          string `yaml:"model" default:"Qwen/Qwen3.8-27B-FP8" helptext:"Hugging Face model repository"`
	Revision       string `yaml:"revision" default:"017b9c7af6b5689d5dd426a76e0bc077eb5ca20a" helptext:"Immutable Hugging Face model commit"`
	CacheDir       string `yaml:"cache_dir" default:"" helptext:"Existing absolute Hugging Face cache root; empty uses state_dir/huggingface"`
}

type Result = qwentypes.Result
